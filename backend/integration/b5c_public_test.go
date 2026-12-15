//go:build integration

package integration_test

import (
	"strings"
	"testing"
	"time"

	"yanmingtong/backend/internal/publishing"
)

func TestB5CPublicLibrary(t *testing.T) {
	db := b5cPool(t)
	g := endpoint(t)
	editor := provision(t, g, "L"+strings.ToUpper(nonce(t)[:10]), "editor")
	anon := newBrowser(t, g)
	var asset string
	must(t, db.QueryRow(t.Context(), `INSERT INTO pub_assets(department_id,name,data,approval_ref) VALUES($1,'guide.txt',$2,'isolated public-library fixture') RETURNING id::text`, editor.dept, []byte("version-specific reviewed bytes")).Scan(&asset))
	for _, kind := range []string{"lecture", "material", "summer_camp", "pre_admission"} {
		t.Run(kind, func(t *testing.T) {
			f := b5cSourceFixture(t, db, editor, kind)
			first := f.candidate(t)
			input := publishing.ReviewInput{Decision: "approve", Reason: "scope checked for fixture", Title: "Campus guide", Preview: "Read the excerpt", Deadline: new(time.Now().UTC().Add(time.Hour)), PublicListed: true, AssetID: &asset}
			reviewPath := "/editorial/candidates/" + first.ID + "/reviews"
			base := "/public/library/" + f.resource + "/"
			deny := func() {
				t.Helper()
				anon.call(t, "GET", base+"content", nil, nil, 404)
				anon.call(t, "GET", base+"attachment", nil, nil, 404)
			}
			deny()
			previewOnly := decodeB1[publishing.Review](t, editor.call(t, "POST", reviewPath, input, nil, 200))
			f.publish(t, first, previewOnly, 0)
			anon.call(t, "GET", "/public/opportunities/"+f.resource+"/preview", nil, nil, 200)
			deny()
			input.PublicFull = true
			if kind == "summer_camp" || kind == "pre_admission" {
				editor.call(t, "POST", reviewPath, input, nil, 422)
				deny()
				return
			}
			input.PublicListed = false
			editor.call(t, "POST", reviewPath, input, nil, 422)
			input.PublicListed = true
			consent := decodeB1[publishing.Review](t, editor.call(t, "POST", reviewPath, input, nil, 200))
			if !consent.PublicFull {
				t.Fatal("full publication consent missing from immutable review")
			}
			deny()
			f.publish(t, first, consent, 1)
			got := decodeB1[publishing.Content](t, anon.call(t, "GET", base+"content", nil, nil, 200))
			file := decodeB1[publishing.Attachment](t, anon.call(t, "GET", base+"attachment", nil, nil, 200))
			if got.Body != first.Body || !got.HasAttachment || file.Name != "guide.txt" || string(file.Data) != "version-specific reviewed bytes" {
				t.Fatal("wrong version or attachment returned to anonymous reader")
			}
			f.text.Store("new protected version")
			next := f.candidate(t)
			if fresh := decodeB1[publishing.Content](t, anon.call(t, "GET", base+"content", nil, nil, 200)); fresh.Body != first.Body {
				t.Fatal("unreviewed source leaked into public library")
			}
			restricted := f.review(t, next, &asset)
			f.publish(t, next, restricted, 2)
			deny()
			anon.call(t, "GET", "/public/opportunities/"+f.resource+"/preview", nil, nil, 200)
			consent = decodeB1[publishing.Review](t, editor.call(t, "POST", "/editorial/candidates/"+next.ID+"/reviews", input, nil, 200))
			f.publish(t, next, consent, 3)
			editor.call(t, "POST", "/editorial/resources/"+f.resource+"/withdraw", publishing.WithdrawInput{ExpectedRevision: 4, Reason: "withdraw anonymous publication"}, nil, 200)
			deny()
		})
	}
}
