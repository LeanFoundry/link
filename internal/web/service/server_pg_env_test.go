package service

import (
	"os"
	"slices"
	"strings"
	"testing"
)

func TestPgConnEnv(t *testing.T) {
	cases := []struct {
		name   string
		dsn    string
		dbname string
		want   []string
	}{
		{
			name:   "keyword form",
			dsn:    "host=db user=xui dbname=xui sslmode=disable",
			dbname: "xui",
			want:   []string{"PGDATABASE=xui", "PGHOST=db", "PGSSLMODE=disable", "PGUSER=xui"},
		},
		{
			name:   "keyword form with quoting and spaces around the equals sign",
			dsn:    `host = db port=6543 dbname=xui password='a b\'c\\d' application_name=''`,
			dbname: "xui",
			want:   []string{"PGAPPNAME=", "PGDATABASE=xui", "PGHOST=db", `PGPASSWORD=a b'c\d`, "PGPORT=6543"},
		},
		{
			name:   "URL keeps the certificate paths",
			dsn:    "postgres://xui:p%40ss@db:5433/xui?sslmode=verify-full&sslrootcert=/c/ca.pem&sslcert=/c/me.pem&sslkey=/c/me.key",
			dbname: "xui",
			want: []string{
				"PGDATABASE=xui", "PGHOST=db", "PGPASSWORD=p@ss", "PGPORT=5433", "PGSSLCERT=/c/me.pem",
				"PGSSLKEY=/c/me.key", "PGSSLMODE=verify-full", "PGSSLROOTCERT=/c/ca.pem", "PGUSER=xui",
			},
		},
		{
			name:   "URL socket directory in the query",
			dsn:    "postgresql:///xui?host=/var/run/postgresql",
			dbname: "xui",
			want:   []string{"PGDATABASE=xui", "PGHOST=/var/run/postgresql"},
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			env, dbname, err := pgConnEnv(tc.dsn)
			if err != nil {
				t.Fatalf("pgConnEnv: %v", err)
			}
			if dbname != tc.dbname {
				t.Errorf("dbname = %q, want %q", dbname, tc.dbname)
			}
			added := slices.Clone(env[len(os.Environ()):])
			slices.Sort(added)
			if !slices.Equal(added, tc.want) {
				t.Errorf("env = %q, want %q", added, tc.want)
			}
		})
	}
}

func TestPgConnEnvRejects(t *testing.T) {
	for name, tc := range map[string]struct{ dsn, want string }{
		"other scheme":        {"mysql://db/xui", `unsupported DSN scheme "mysql"`},
		"no database":         {"host=db user=xui", "PostgreSQL DSN is missing a database name"},
		"word without equals": {"host=db xui", "invalid keyword/value DSN"},
		"unterminated quote":  {"dbname=xui password='abc", "invalid keyword/value DSN"},
	} {
		t.Run(name, func(t *testing.T) {
			_, _, err := pgConnEnv(tc.dsn)
			if err == nil || strings.TrimSpace(err.Error()) != tc.want {
				t.Fatalf("error = %v, want %q", err, tc.want)
			}
		})
	}
}
