// Command account is an offline operator tool. Use a restricted operator
// DATABASE_URL. Passwords are accepted only on a pipe/file, never argv or a TTY.
package main

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"os/signal"
	"regexp"
	"strings"
	"syscall"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
	"golang.org/x/sys/unix"
	"yanmingtong/backend/internal/core"
	"yanmingtong/backend/internal/identity"
)

const usage = `account bootstrap
account provision --identifier ID [--identifier ALIAS] --display-name NAME --department CODE --role ROLE
account grant --identifier ID --department CODE --role ROLE
account reset|disable --identifier ID
account fixtures --prefix CODE

DATABASE_URL is required. On a blank installation, run bootstrap with stdin and stdout
attached to a terminal. It prints a single-use setup code valid for 15 minutes.
Running bootstrap again replaces the code. Never log, redirect or share it.
For other commands, supply one password line via piped stdin for provision/reset,
or four distinct lines for fixtures: academic-a, academic-b, teacher, multi.
Password: at least 12 characters and at most 1024 UTF-8 bytes. No default password.
Provision/reset issue a temporary password. The user must change it on first login.
--fixture is restricted to isolated test and localhost preview accounts.
Provision/grant flags: --department-name, --major-code, --major-name, --valid-from,
--valid-until (RFC3339). Use uppercase dictionary codes; omitted names reuse existing
names, defaulting to the code only for new entries. Use --reason for a non-sensitive
change reason/ticket. Except for bootstrap, output is JSON. No password is emitted.`

func main() {
	ctx, cancel := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer cancel()
	if err := run(ctx, os.Args[1:]); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}

func run(ctx context.Context, args []string) error {
	if len(args) == 0 {
		return errors.New(usage)
	}
	cmd := args[0]
	var defaultReason string
	switch cmd {
	case "bootstrap":
		if len(args) != 1 {
			return errors.New("account bootstrap accepts no arguments")
		}
		if !terminal(os.Stdin) || !terminal(os.Stdout) {
			return errors.New("account bootstrap requires an interactive terminal on stdin and stdout")
		}
	case "provision":
		defaultReason = "运营开通账号及初始身份"
	case "grant":
		defaultReason = "运营配置有效身份"
	case "reset":
		defaultReason = "运营处理密码重置，撤销所有会话"
	case "disable":
		defaultReason = "运营停用账号，撤销所有会话"
	case "fixtures":
		defaultReason = "创建隔离验收数据"
	case "-h", "--help", "help":
		fmt.Println(usage)
		return nil
	default:
		return errors.New(usage)
	}
	f := flag.NewFlagSet("account", flag.ContinueOnError)
	f.SetOutput(io.Discard)
	var ids []string
	var fixture bool
	if cmd == "provision" || cmd == "reset" {
		f.BoolVar(&fixture, "fixture", false, "isolated acceptance or local preview account")
	}
	var display, prefix, start, end string
	var g identity.GrantSpec
	if cmd == "fixtures" {
		f.StringVar(&prefix, "prefix", "", "fixture identifier and department prefix")
	} else if cmd != "bootstrap" {
		f.Func("identifier", "login identifier", func(s string) error { ids = append(ids, s); return nil })
	}
	if cmd == "provision" {
		f.StringVar(&display, "display-name", "", "account display name")
	}
	if cmd == "provision" || cmd == "grant" {
		f.StringVar(&g.Department, "department", "", "department code")
		f.StringVar(&g.DepartmentName, "department-name", "", "department display name")
		f.StringVar(&g.MajorCode, "major-code", "", "major code")
		f.StringVar(&g.MajorName, "major-name", "", "major display name")
		f.StringVar(&g.Role, "role", "", "binding role")
		f.StringVar(&start, "valid-from", "", "inclusive grant start")
		f.StringVar(&end, "valid-until", "", "exclusive grant end")
	}
	reason := f.String("reason", defaultReason, "non-sensitive reason or change ticket")
	if err := f.Parse(args[1:]); errors.Is(err, flag.ErrHelp) {
		fmt.Println(usage)
		return nil
	} else if err != nil || f.NArg() != 0 {
		return errors.New("invalid arguments; see account --help")
	}
	if (cmd != "fixtures" && cmd != "bootstrap" && len(ids) == 0) || (cmd != "provision" && len(ids) > 1) {
		return errors.New("provide --identifier (repeat only for provision)")
	}
	for _, arg := range []struct {
		value string
		dst   *time.Time
	}{{start, &g.ValidFrom}, {end, &g.ValidUntil}} {
		if arg.value != "" {
			t, err := time.Parse(time.RFC3339, arg.value)
			if err != nil {
				return errors.New("invalid date; use RFC3339 with time zone")
			}
			*arg.dst = t
		}
	}
	url := os.Getenv("DATABASE_URL")
	if url == "" {
		return errors.New("DATABASE_URL is required")
	}
	if fixture && (len(ids) != 1 || !fixtureAllowed(cmd, ids[0], g)) {
		return errors.New("--fixture is only valid for isolated acceptance or local preview accounts")
	}
	pool, err := pgxpool.New(ctx, url)
	if err != nil {
		return errors.New("cannot open database configuration")
	}
	defer pool.Close()
	svc := identity.New(pool)
	var out any
	switch cmd {
	case "bootstrap":
		var code string
		code, err = svc.IssueBootstrap(ctx)
		if err == nil {
			_, err = fmt.Fprintln(os.Stdout, code)
			return err
		}
	case "provision", "reset", "fixtures":
		count := 1
		if cmd == "fixtures" {
			if !fixturePrefix.MatchString(prefix) {
				return errors.New("provide an alphanumeric fixture --prefix (max 32, '_' and '-' allowed)")
			}
			count = 4
		}
		info, statErr := os.Stdin.Stat()
		if statErr != nil || info.Mode()&os.ModeCharDevice != 0 {
			return errors.New("supply the password(s) via a pipe or protected file, not a terminal")
		}
		pw, readErr := passwords(os.Stdin, count)
		if readErr != nil {
			return readErr
		}
		switch cmd {
		case "reset":
			reset := svc.ResetTemporary
			if fixture {
				reset = svc.Reset
			}
			uid, e := reset(ctx, ids[0], pw[0], *reason)
			out, err = userResult{uid}, e
		case "provision":
			provision := svc.ProvisionTemporary
			if fixture {
				provision = svc.Provision
			}
			created, e := provision(ctx, []identity.AccountSpec{{Identifiers: ids, DisplayName: display, Password: pw[0], Grants: []identity.GrantSpec{g}}}, *reason)
			err = e
			if err == nil {
				out = grantResult{created[0].UserID, created[0].Bindings[0]}
			}
		case "fixtures":
			created, e := svc.Provision(ctx, fixtures(strings.ToUpper(prefix), pw), *reason)
			err = e
			out = struct {
				Accounts []identity.AccountResult `json:"accounts"`
			}{created}
		}
	case "grant":
		uid, result, e := svc.Grant(ctx, ids[0], g, *reason)
		out, err = grantResult{uid, result}, e
	case "disable":
		uid, e := svc.Disable(ctx, ids[0], *reason)
		out, err = userResult{uid}, e
	}
	if err != nil {
		var p *core.Problem
		if errors.As(err, &p) {
			return p
		}
		// pgx errors can contain connection details or conflicting private values.
		return errors.New("account operation failed; check operator connection, migration and privileges")
	}
	return json.NewEncoder(os.Stdout).Encode(out)
}

// Character devices also include /dev/null. Require a terminal ioctl on both
// streams before issuing a code, so redirection cannot rotate or capture it.
func terminal(f *os.File) bool {
	_, err := unix.IoctlGetWinsize(int(f.Fd()), unix.TIOCGWINSZ)
	return err == nil
}

type userResult struct {
	UserID string `json:"userId"`
}

type grantResult struct {
	UserID string `json:"userId"`
	identity.GrantResult
}

func passwords(r io.Reader, count int) ([]string, error) {
	s := bufio.NewScanner(r)
	s.Buffer(make([]byte, identity.MaxPasswordBytes+2), identity.MaxPasswordBytes+2)
	p := make([]string, 0, count)
	for s.Scan() {
		if len(p) == count || len(s.Bytes()) > identity.MaxPasswordBytes {
			return nil, errors.New("unexpected number or length of password lines")
		}
		line := s.Text()
		for _, prev := range p {
			if prev == line {
				return nil, errors.New("supply distinct passwords for separate fixture accounts")
			}
		}
		p = append(p, line)
	}
	if s.Err() != nil || len(p) != count {
		return nil, errors.New("incorrect number or length of password lines")
	}
	return p, nil
}

// No per-user opt-out for normal operator commands. Acceptance uses a
// disposable database; local preview uses the roster generated by infra.
func fixtureAllowed(cmd, id string, grant identity.GrantSpec) bool {
	if testDB := os.Getenv("B0_TEST_DATABASE_URL"); testDB != "" && testDB == os.Getenv("DATABASE_URL") {
		return cmd == "provision" && testIdentifier.MatchString(id)
	}
	if os.Getenv("APP_ALLOW_LOCAL_HTTP") != "true" || os.Getenv("APP_ORIGIN") != "http://localhost:8080" || !previewIdentifier.MatchString(id) {
		return false
	}
	if cmd == "reset" {
		return strings.HasPrefix(id, "YMT-ADMIN-")
	}
	return (grant.Department == "PREVIEW" || grant.Department == "PREVIEW-SECOND") && grant.MajorCode == "PREVIEW-STUDY"
}

var testIdentifier = regexp.MustCompile(`^(U[a-f0-9]{12}|E2E-[A-Z]+-[a-f0-9]{8})$`)
var previewIdentifier = regexp.MustCompile(`^YMT-(ADMIN|(SECOND_)?(DIRECTOR|ACADEMIC|FINANCE|ADVISOR|TEACHER|SALES|BLOGGER|STUDENT|EDITOR|GUEST))-[A-F0-9]{6}$`)

var fixturePrefix = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9_-]{0,31}$`)

func fixtures(prefix string, p []string) []identity.AccountSpec {
	grant := func(dept, role string) identity.GrantSpec {
		return identity.GrantSpec{Department: prefix + "-" + dept, MajorCode: "TEST", Role: role}
	}
	var accounts []identity.AccountSpec
	for i, spec := range []struct {
		suffix string
		grants []identity.GrantSpec
	}{
		{"ACADEMIC-A", []identity.GrantSpec{grant("A", "academic")}},
		{"ACADEMIC-B", []identity.GrantSpec{grant("B", "academic")}},
		{"TEACHER", []identity.GrantSpec{grant("A", "teacher")}},
		{"MULTI", []identity.GrantSpec{grant("A", "academic"), grant("B", "finance")}},
	} {
		id := prefix + "-" + spec.suffix
		accounts = append(accounts, identity.AccountSpec{Identifiers: []string{id}, DisplayName: id, Grants: spec.grants, Password: p[i]})
	}
	return accounts
}
