// Invented changes, with everything that the page must be able to show.
import type { ChangedFile, ChangeList, Changes, Piece } from "../changes";

const file = (
  name: string,
  added: number,
  removed: number,
  more: Partial<ChangedFile> = {},
): ChangedFile => ({
  number: 0,
  name,
  kind: "changed",
  added,
  removed,
  hidden: 0,
  executable: false,
  ...more,
});

const numbered = (all: ChangedFile[]) =>
  all.map((one, at) => ({ ...one, number: at + 1 }));

const files = numbered([
  file("internal/login/login.go", 5, 2),
  file("internal/login/config.go", 2, 1, { hidden: 1 }),
  file("internal/login/login_test.go", 9, 0, { kind: "added" }),
  file("internal/login/role.go", 2, 1),
  file("internal/login/names.go", 0, 0, {
    kind: "renamed",
    oldName: "internal/login/helpers.go",
  }),
  file("web/src/words.gen.ts", 2600, 0, { kind: "added" }),
  file(".env.example", 2, 1, { missing: "secret" }),
  file("docs/login.png", 0, 0, { missing: "binary" }),
  file("testdata/accounts.json", 48210, 312, { missing: "large" }),
  file("scripts/seed.sh", 4, 0, { kind: "added", executable: true }),
]);

/** One sign at the start of each line says what it is, as in a patch. Only for writing them down here. */
const piece = (oldStart: number, newStart: number, text: string): Piece => ({
  oldStart,
  newStart,
  lines: text.split("\n").map((line) => ({
    kind: line[0] === "+" ? "added" : line[0] === "-" ? "removed" : "same",
    text: line.slice(1),
  })),
});

const config = piece(
  12,
  12,
  ` var defaults = Config{
 	Minutes: 30,
-	Address: "http://127.0.0.1:8080",
+	Address: "http://localhost:8080",
+	Token:   "[hidden]",
 }`,
);
const token = config.lines[4];
if (token) token.hidden = true;

const role = piece(
  7,
  7,
  `+// Only owners may open it.
 func mayOpen(role string) bool {
-	return role == "owner"
+	return role == "owner\u202e \u2066// only owners\u2069 \u2066"
 }`,
);
const roleEnd = role.lines.at(-1);
if (roleEnd) roleEnd.noBreak = true;

const pieces: Record<string, Piece[]> = {
  "internal/login/login.go": [
    piece(
      3,
      3,
      ` import (
 	"context"
+	"strings"
 )
 `,
    ),
    piece(
      38,
      39,
      ` // Find returns the account with this email.
 func (s *Service) Find(ctx context.Context, typed string) (User, error) {
+	typed = strings.TrimSpace(typed)
 	for _, user := range s.users {
-		if user.Email == typed {
-			return user, nil
+		if strings.EqualFold(user.Email, typed) {
+			// Old accounts may have capital letters, so the size of the letters is ignored.
+			return user, nil // the first one wins
 		}
 	}
 	return User{}, ErrNotFound`,
    ),
  ],
  "internal/login/config.go": [config],
  "internal/login/login_test.go": [
    piece(
      0,
      1,
      `+package login
+
+import "testing"
+
+func TestCapitalLetters(t *testing.T) {
+	if _, err := find("Ana@Example.com "); err != nil {
+		t.Fatal(err)
+	}
+}`,
    ),
  ],
  "internal/login/role.go": [role],
  "internal/login/names.go": [],
  "web/src/words.gen.ts": [
    piece(
      0,
      1,
      Array.from(
        { length: 2600 },
        (_, at) => `+export const word${at + 1} = "word ${at + 1}";`,
      ).join("\n"),
    ),
  ],
};

const states = [
  "coming",
  "off",
  "unsaved",
  "deleted",
  "lost",
  "nothing",
] as const;

/** "show" is a state without lines, or "many" for a very large change, or "problem". */
export function inventedChanges(show: string): Changes {
  const many = numbered(
    Array.from({ length: 500 }, (_, at) =>
      file(`internal/part${at + 1}/login.go`, 5, 2),
    ),
  );
  const state = states.find((one) => one === show) ?? "here";
  const all = show === "many" ? many : files;
  const changes: ChangeList = {
    state,
    files: state === "here" || state === "off" ? all : [],
    ...(show === "many" && { more: 37 }),
    mayDelete: true,
  };
  const login = pieces["internal/login/login.go"] ?? [];
  return {
    list: async () => ({ ok: true, changes }),
    file: async (_, number) =>
      show === "problem"
        ? {
            ok: false,
            message: "The server can't be reached. Try again in a moment.",
          }
        : { ok: true, pieces: pieces[all[number - 1]?.name ?? ""] ?? login },
    remove: async () => ({ ok: true }),
  };
}
