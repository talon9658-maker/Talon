package storage

import (
	"context"
	"database/sql/driver"
	"strconv"
	"strings"

	"github.com/jackc/pgx/v5/stdlib"
)

type postgresConnector struct{ driver.Connector }

func (connector postgresConnector) Connect(ctx context.Context) (driver.Conn, error) {
	conn, err := connector.Connector.Connect(ctx)
	if err != nil {
		return nil, err
	}
	return &postgresConn{conn.(*stdlib.Conn)}, nil
}

type postgresConn struct{ *stdlib.Conn }

// The shared schema represents flags and Unix timestamps as 64-bit integers.
func (conn *postgresConn) CheckNamedValue(arg *driver.NamedValue) error {
	value, err := driver.DefaultParameterConverter.ConvertValue(arg.Value)
	if flag, ok := value.(bool); ok {
		value = int64(0)
		if flag {
			value = int64(1)
		}
	}
	arg.Value = value
	return err
}

func (conn *postgresConn) PrepareContext(ctx context.Context, query string) (driver.Stmt, error) {
	return conn.Conn.PrepareContext(ctx, postgresSQL(query, nil))
}

func (conn *postgresConn) ExecContext(ctx context.Context, query string, args []driver.NamedValue) (driver.Result, error) {
	return conn.Conn.ExecContext(ctx, postgresSQL(query, args), args)
}

func (conn *postgresConn) QueryContext(ctx context.Context, query string, args []driver.NamedValue) (driver.Rows, error) {
	return conn.Conn.QueryContext(ctx, postgresSQL(query, args), args)
}

// Translate SQLite bind markers in application SQL, preserving quoted strings,
// identifiers, comments, and the numbering of explicit parameters. Runtime
// casts preserve argument types in comparisons such as $1=0 and SELECT lists.
func postgresSQL(query string, args []driver.NamedValue) string {
	var out strings.Builder
	var highest int
	for i := 0; i < len(query); {
		start := i
		if strings.HasPrefix(query[i:], "--") {
			end := strings.IndexByte(query[i:], '\n')
			if end < 0 {
				end = len(query) - i
			}
			i += end
		} else if strings.HasPrefix(query[i:], "/*") {
			end := strings.Index(query[i+2:], "*/")
			i = len(query)
			if end >= 0 {
				i = start + end + 4
			}
		} else if query[i] == '\'' || query[i] == '"' {
			quote := query[i]
			i++
			for i < len(query) {
				i++
				if query[i-1] == quote {
					if i == len(query) || query[i] != quote {
						break
					}
					i++
				}
			}
		} else if query[i] == '?' || query[i] == '$' && i+1 < len(query) && query[i+1] >= '0' && query[i+1] <= '9' {
			i++
			for i < len(query) && query[i] >= '0' && query[i] <= '9' {
				i++
			}
			ordinal := highest + 1
			if i > start+1 {
				ordinal, _ = strconv.Atoi(query[start+1 : i])
			}
			highest = max(highest, ordinal)
			out.WriteByte('$')
			out.WriteString(strconv.Itoa(ordinal))
			if ordinal > 0 && ordinal <= len(args) {
				switch args[ordinal-1].Value.(type) {
				case int64:
					out.WriteString("::bigint")
				case float64:
					out.WriteString("::double precision")
				}
			}
			continue
		} else {
			i++
		}
		out.WriteString(query[start:i])
	}
	return out.String()
}
