package storage

import (
	"context"
	"strings"
)

// SQLite numbered placeholders.
//
// SQLite's own grammar binds both `?N` and `$N` to parameter index N, so
// `SELECT $2, $1` and `SELECT ?2, ?1` return the same pair in the same order.
// modernc.org/sqlite also binds `$N` by index, but that is a private extension:
// a driver that follows the core tokenizer's *named*-parameter rule assigns
// indices by first appearance, which silently reorders arguments for the
// out-of-order statements Keel uses. `?N` is the portable spelling of the same
// number, so SQLite-executed SQL writes `?N` and never `$N`.
//
// SQLitePlaceholders rewrites a PostgreSQL-shaped statement (`$1`, `$2`, ...)
// into that portable form without touching the index or the argument order. It
// is a text rewrite for bind-marker spelling only: every value still travels as
// a bind parameter, and no value is ever interpolated into SQL. It accepts
// multi-digit indices and leaves `$0`, `$name` and an existing `?N` untouched.
//
// The scan follows SQLite's tokenizer rather than matching `$` blindly, so a
// quoted value or comment that happens to contain a placeholder survives:
// `SELECT '$1' AS literal` stays literal text, while `WHERE id = $1` becomes
// `WHERE id = ?1`. It skips:
//
//   - `'...'` string literals (a doubled single quote `'` `'` is an escaped quote),
//   - `"..."` and `...` quoted identifiers (doubled quote = escaped quote),
//   - `[...]` bracketed identifiers,
//   - `-- line` and `/* block */` comments;
//
// and it treats `$` as a marker only at a token boundary: a `$` glued to an
// identifier character on either side (`foo$1`, `$1bar`) is part of a name, not
// a numbered parameter.
func SQLitePlaceholders(query string) string {
	var b strings.Builder
	b.Grow(len(query))
	for i := 0; i < len(query); {
		switch query[i] {
		case '\'', '"', '`':
			end := quotedEnd(query, i, query[i])
			b.WriteString(query[i:end])
			i = end
		case '[':
			end := bracketedEnd(query, i)
			b.WriteString(query[i:end])
			i = end
		case '-':
			if i+1 < len(query) && query[i+1] == '-' {
				end := lineCommentEnd(query, i)
				b.WriteString(query[i:end])
				i = end
				continue
			}
			b.WriteByte(query[i])
			i++
		case '/':
			if i+1 < len(query) && query[i+1] == '*' {
				end := blockCommentEnd(query, i)
				b.WriteString(query[i:end])
				i = end
				continue
			}
			b.WriteByte(query[i])
			i++
		case '$':
			start, end, ok := numberedMarker(query, i)
			if !ok {
				b.WriteByte(query[i])
				i++
				continue
			}
			b.WriteByte('?')
			b.WriteString(query[start:end])
			i = end
		default:
			b.WriteByte(query[i])
			i++
		}
	}
	return b.String()
}

// quotedEnd returns the offset just past the closing quote of a literal or
// identifier that starts at open. SQL escapes the delimiter by doubling it,
// which is the only escape SQLite's tokenizer recognizes.
func quotedEnd(query string, open int, quote byte) int {
	for i := open + 1; i < len(query); i++ {
		if query[i] != quote {
			continue
		}
		if i+1 < len(query) && query[i+1] == quote {
			i++ // escaped quote: skip the pair
			continue
		}
		return i + 1
	}
	return len(query) // unterminated: keep the rest verbatim
}

// bracketedEnd returns the offset just past `]` for a `[...]` identifier. A
// bracketed name has no escape sequence.
func bracketedEnd(query string, open int) int {
	if close := strings.IndexByte(query[open:], ']'); close >= 0 {
		return open + close + 1
	}
	return len(query)
}

// lineCommentEnd returns the offset of the newline that ends a `--` comment,
// keeping the newline itself in the statement.
func lineCommentEnd(query string, start int) int {
	if newline := strings.IndexByte(query[start:], '\n'); newline >= 0 {
		return start + newline
	}
	return len(query)
}

// blockCommentEnd returns the offset just past `*/`. An unterminated block
// comment consumes the rest, exactly as SQLite would.
func blockCommentEnd(query string, start int) int {
	if end := strings.Index(query[start+2:], "*/"); end >= 0 {
		return start + 2 + end + 2
	}
	return len(query)
}

// numberedMarker reports whether query[at] starts a `$N` bind marker and
// returns the digit span (without the `$`). A marker needs a 1-9 first digit and
// token boundaries on both sides: SQLite reads `$0` and `$name` as named
// parameters, and `foo$1`/`$1bar` as part of an identifier.
func numberedMarker(query string, at int) (start, end int, ok bool) {
	if at+1 >= len(query) {
		return 0, 0, false
	}
	if query[at+1] < '1' || query[at+1] > '9' {
		return 0, 0, false
	}
	if at > 0 && placeholderIdentChar(query[at-1]) {
		return 0, 0, false
	}
	start = at + 1
	end = start
	for end < len(query) && query[end] >= '0' && query[end] <= '9' {
		end++
	}
	if end < len(query) && placeholderIdentChar(query[end]) {
		return 0, 0, false
	}
	return start, end, true
}

// placeholderIdentChar reports whether c can continue an unquoted SQLite
// identifier or keyword. On both sides of a `$` it means the `$` is part of a
// name rather than the start of a parameter.
func placeholderIdentChar(c byte) bool {
	switch {
	case c >= 'a' && c <= 'z', c >= 'A' && c <= 'Z', c >= '0' && c <= '9':
		return true
	case c == '_' || c == '$':
		return true
	case c >= 0x80: // any non-ASCII byte: part of an identifier
		return true
	}
	return false
}

// RebindSQLite wraps db so every statement and transaction it hands out runs
// the SQLite placeholder rewrite first. Dual-dialect code (one SQL text for
// PostgreSQL and SQLite) keeps writing `$N` and is portable because the SQLite
// handle normalizes at the boundary; SQLite-only code writes `?N` directly.
func RebindSQLite(db DB) DB {
	if db == nil {
		return nil
	}
	return rebindDB{DB: db}
}

type rebindDB struct{ DB }

func (d rebindDB) Query(ctx context.Context, query string, args ...any) (Rows, error) {
	return d.DB.Query(ctx, SQLitePlaceholders(query), args...)
}

func (d rebindDB) QueryRow(ctx context.Context, query string, args ...any) Row {
	return d.DB.QueryRow(ctx, SQLitePlaceholders(query), args...)
}

func (d rebindDB) Exec(ctx context.Context, query string, args ...any) (Result, error) {
	return d.DB.Exec(ctx, SQLitePlaceholders(query), args...)
}

func (d rebindDB) Begin(ctx context.Context) (Tx, error) {
	tx, err := d.DB.Begin(ctx)
	if err != nil {
		return nil, err
	}
	return rebindTx{Tx: tx}, nil
}

func (d rebindDB) Acquire(ctx context.Context) (Conn, error) {
	conn, err := d.DB.Acquire(ctx)
	if err != nil {
		return nil, err
	}
	return rebindConn{Conn: conn}, nil
}

type rebindTx struct{ Tx }

func (t rebindTx) Query(ctx context.Context, query string, args ...any) (Rows, error) {
	return t.Tx.Query(ctx, SQLitePlaceholders(query), args...)
}

func (t rebindTx) QueryRow(ctx context.Context, query string, args ...any) Row {
	return t.Tx.QueryRow(ctx, SQLitePlaceholders(query), args...)
}

func (t rebindTx) Exec(ctx context.Context, query string, args ...any) (Result, error) {
	return t.Tx.Exec(ctx, SQLitePlaceholders(query), args...)
}

func (t rebindTx) Begin(ctx context.Context) (Tx, error) {
	nested, err := t.Tx.Begin(ctx)
	if err != nil {
		return nil, err
	}
	return rebindTx{Tx: nested}, nil
}

type rebindConn struct{ Conn }

func (c rebindConn) Query(ctx context.Context, query string, args ...any) (Rows, error) {
	return c.Conn.Query(ctx, SQLitePlaceholders(query), args...)
}

func (c rebindConn) QueryRow(ctx context.Context, query string, args ...any) Row {
	return c.Conn.QueryRow(ctx, SQLitePlaceholders(query), args...)
}

func (c rebindConn) Exec(ctx context.Context, query string, args ...any) (Result, error) {
	return c.Conn.Exec(ctx, SQLitePlaceholders(query), args...)
}

func (c rebindConn) Begin(ctx context.Context) (Tx, error) {
	tx, err := c.Conn.Begin(ctx)
	if err != nil {
		return nil, err
	}
	return rebindTx{Tx: tx}, nil
}
