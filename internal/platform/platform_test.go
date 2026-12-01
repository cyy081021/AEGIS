package platform

import (
	"context"
	"database/sql"
	"database/sql/driver"
	"errors"
	"io"
	"testing"
)

type roleConnector struct{ role string }
type authorizeTestConn struct{ role string }
type authorizeTestTx struct{}
type authorizeTestRows struct {
	role string
	done bool
}

func (c roleConnector) Connect(context.Context) (driver.Conn, error) {
	return authorizeTestConn{role: c.role}, nil
}
func (c roleConnector) Driver() driver.Driver            { return c }
func (c roleConnector) Open(string) (driver.Conn, error) { return authorizeTestConn{role: c.role}, nil }
func (authorizeTestConn) Prepare(string) (driver.Stmt, error) {
	return nil, errors.New("unexpected prepare")
}
func (authorizeTestConn) Close() error              { return nil }
func (authorizeTestConn) Begin() (driver.Tx, error) { return authorizeTestTx{}, nil }
func (authorizeTestTx) Commit() error               { return nil }
func (authorizeTestTx) Rollback() error             { return nil }
func (c authorizeTestConn) QueryContext(_ context.Context, _ string, args []driver.NamedValue) (driver.Rows, error) {
	if len(args) != 2 || args[0].Value != int64(7) || args[1].Value != "actor" {
		return nil, errors.New("role lookup lost the project or actor binding")
	}
	return &authorizeTestRows{role: c.role}, nil
}
func (r *authorizeTestRows) Columns() []string { return []string{"role"} }
func (r *authorizeTestRows) Close() error      { return nil }
func (r *authorizeTestRows) Next(dst []driver.Value) error {
	if r.done || r.role == "" {
		return io.EOF
	}
	r.done = true
	dst[0] = r.role
	return nil
}

func TestAuthorizeRoleOrderingAndNoRows(t *testing.T) {
	cases := []struct {
		name, role, minimum string
		wantErr             error
	}{
		{name: "viewer satisfies viewer", role: "viewer", minimum: "viewer"},
		{name: "editor satisfies viewer", role: "editor", minimum: "viewer"},
		{name: "owner satisfies editor", role: "owner", minimum: "editor"},
		{name: "viewer cannot edit", role: "viewer", minimum: "editor", wantErr: ErrForbidden},
		{name: "editor cannot own", role: "editor", minimum: "owner", wantErr: ErrForbidden},
		{name: "unknown role denied", role: "auditor", minimum: "viewer", wantErr: ErrForbidden},
		{name: "unknown minimum denied", role: "owner", minimum: "admin", wantErr: ErrForbidden},
		{name: "missing membership denied", role: "", minimum: "viewer", wantErr: ErrForbidden},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			db := sql.OpenDB(roleConnector{role: tc.role})
			defer db.Close()
			tx, err := db.BeginTx(context.Background(), nil)
			if err != nil {
				t.Fatal(err)
			}
			defer tx.Rollback()
			err = Authorize(WithActor(context.Background(), "actor"), tx, 7, tc.minimum)
			if tc.wantErr != nil {
				if !errors.Is(err, tc.wantErr) {
					t.Fatalf("Authorize() error = %v, want %v", err, tc.wantErr)
				}
			} else if err != nil {
				t.Fatalf("Authorize() error = %v", err)
			}
		})
	}
}

// Public IDs are positive canonical int64 strings. A rejected wire value
// must leave an existing binding untouched.
func TestDecimalIDKeepsCanonicalPositiveIdentity(t *testing.T) {
	for _, tc := range []struct {
		wire string
		want DecimalID
	}{
		{`"1"`, 1}, {`"9223372036854775807"`, 9223372036854775807},
		{`"9223372036854775808"`, 0}, {`"01"`, 0}, {`"0"`, 0}, {`1`, 0},
		{`"-1"`, 0}, {`"+1"`, 0}, {`"1 "`, 0}, {`"一"`, 0}, {`null`, 0},
	} {
		id := DecimalID(17)
		err := id.UnmarshalJSON([]byte(tc.wire))
		if tc.want == 0 {
			if !errors.Is(err, ErrInvalid) || id != 17 {
				t.Errorf("rejected %s: id=%d error=%v", tc.wire, id, err)
			}
		} else if err != nil || id != tc.want {
			t.Errorf("accepted %s: id=%d error=%v", tc.wire, id, err)
		}
	}
}

func TestReasonExposesStableCodeAndWrapsBase(t *testing.T) {
	base := errors.New("classified failure")
	err := Reason(base, "fixed_reason")
	var safe interface{ SafeReason() string }
	if !errors.As(err, &safe) || safe.SafeReason() != "fixed_reason" {
		t.Fatalf("SafeReason() = %v, want fixed_reason", safe)
	}
	if !errors.Is(err, base) {
		t.Fatalf("Reason() must preserve errors.Is for its base error")
	}
}
