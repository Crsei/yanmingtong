// Keep accepted spellings in sync with backend/internal/identity/identifier.go.
// Lookup and case normalization belong to the server; retain the user's spelling.
export function trimIdentifier(value: string): string {
  return value.replace(/^\p{White_Space}+|\p{White_Space}+$/gu, '');
}

const employee = /^[A-Za-z0-9][A-Za-z0-9._-]{0,63}$/;
const mailAtom = /^[A-Za-z0-9!#$%&'*+/=?^_`{|}~-]+$/;
const domainLabel = /^[A-Za-z0-9](?:[A-Za-z0-9-]{0,61}[A-Za-z0-9])?$/;
const international = /^\+[1-9][0-9]{7,14}$/;

// Only the employee login form accepts aliases. Setup still requires a fixed identifier.
export function isSignInName(value: string): boolean {
  const s = trimIdentifier(value);
  return isLoginIdentifier(s) || /^\p{L}[\p{L}\p{M}\p{Nd} .'’·_-]{0,127}$/u.test(s);
}

export function isLoginIdentifier(value: string): boolean {
  const s = trimIdentifier(value);
  // All accepted characters after trimming are ASCII, so the length of any
  // accepted identifier is also its UTF-8 byte length.
  if (!s || s.length > 254) return false;
  const at = s.indexOf('@');
  if (at !== -1) {
    return at <= 64 && s.slice(0, at).split('.').every(atom => mailAtom.test(atom))
      && s.slice(at + 1).split('.').every(label => domainLabel.test(label));
  }
  if (/^[0-9+(]/.test(s)) {
    const digits = s.replace(/[ ()-]/g, '');
    if (/^1[3-9][0-9]{9}$/.test(digits) || international.test(digits.replace(/^00/, '+'))) return true;
  }
  return employee.test(s);
}
