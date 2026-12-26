package execpolicy

import "strings"

// MaxNameBytes bounds a command name/alias token (matching the sandbox rule
// language). MaxPatternBytes bounds a command glob pattern: a bounded shell
// glob is at most 64 bytes and contains no path separator, so a pattern can
// never reach outside the command basename.
const (
	MaxNameBytes    = 64
	MaxPatternBytes = 64
	MaxRules        = 256
)

// ValidToken reports whether name matches the shared command token grammar:
// a lowercase letter followed by lowercase letters, digits, '.', '_' or '-',
// at most MaxNameBytes bytes.
func ValidToken(name string) bool {
	if len(name) == 0 || len(name) > MaxNameBytes {
		return false
	}
	first := name[0]
	if first < 'a' || first > 'z' {
		return false
	}
	for index := 1; index < len(name); index++ {
		c := name[index]
		switch {
		case c >= 'a' && c <= 'z', c >= '0' && c <= '9', c == '.', c == '_', c == '-':
		default:
			return false
		}
	}
	return true
}

// ValidatePattern checks a bounded command glob: non-empty, at most
// MaxPatternBytes, no '/' or '\\' (it matches a basename only), characters in
// [a-z0-9._*?[]-] and balanced [class] blocks. Returns a short reason when
// invalid (empty string when valid).
func ValidatePattern(pattern string) string {
	if pattern == "" {
		return "pattern is empty"
	}
	if len(pattern) > MaxPatternBytes {
		return "pattern is longer than 64 bytes"
	}
	inClass := false
	classMembers := 0
	for index := 0; index < len(pattern); index++ {
		c := pattern[index]
		if inClass {
			if c == ']' && classMembers > 0 {
				inClass = false
				continue
			}
			if c == '/' || c == '\\' || c == '[' {
				return "pattern character class is malformed"
			}
			classMembers++
			continue
		}
		switch {
		case c == '/':
			return "pattern must not contain a path separator"
		case c == '\\':
			return "pattern must not contain a backslash"
		case c == '[':
			inClass = true
			classMembers = 0
		case c == ']':
			return "pattern has an unmatched ]"
		case c == '*' || c == '?':
		case c >= 'a' && c <= 'z', c >= '0' && c <= '9', c == '.', c == '_', c == '-':
		default:
			return "pattern contains an unsupported character"
		}
	}
	if inClass {
		return "pattern has an unclosed character class"
	}
	return ""
}

// commandBasename normalizes a command token to the basename used for rule
// matching: surrounding whitespace is trimmed and any directory prefix is
// dropped, so explicit paths (./node, /usr/bin/node) match the same rules as
// the bare name. The basename is what audit rows publish (never a host path).
func commandBasename(name string) string {
	name = strings.TrimSpace(name)
	if name == "" {
		return ""
	}
	name = strings.ReplaceAll(name, "\\", "/")
	if index := strings.LastIndexByte(name, '/'); index >= 0 {
		name = name[index+1:]
	}
	return name
}

// Basename returns the normalized command basename used for rule matching.
func Basename(name string) string { return commandBasename(name) }

// globToken is one compiled pattern position.
type globToken struct {
	kind byte // 'c', '*', '?', '['
	lit  byte
	set  [256]bool
}

// compileGlob expands a pattern validated by ValidatePattern into tokens. A
// malformed pattern yields nil (never matches).
func compileGlob(pattern string) []globToken {
	if ValidatePattern(pattern) != "" {
		return nil
	}
	tokens := make([]globToken, 0, len(pattern))
	for index := 0; index < len(pattern); index++ {
		c := pattern[index]
		switch c {
		case '*':
			if len(tokens) > 0 && tokens[len(tokens)-1].kind == '*' {
				continue
			}
			tokens = append(tokens, globToken{kind: '*'})
		case '?':
			tokens = append(tokens, globToken{kind: '?'})
		case '[':
			tok := globToken{kind: '['}
			index++
			negate := false
			if index < len(pattern) && (pattern[index] == '!' || pattern[index] == '^') {
				negate = true
				index++
			}
			closed := false
			members := 0
			for ; index < len(pattern); index++ {
				if pattern[index] == ']' && members > 0 {
					closed = true
					break
				}
				if index+2 < len(pattern) && pattern[index+1] == '-' && pattern[index+2] != ']' {
					lo, hi := pattern[index], pattern[index+2]
					if lo > hi {
						lo, hi = hi, lo
					}
					for ch := int(lo); ch <= int(hi); ch++ {
						tok.set[byte(ch)] = true
					}
					index += 2
					members++
					continue
				}
				tok.set[pattern[index]] = true
				members++
			}
			if !closed {
				return nil
			}
			if negate {
				for i := range tok.set {
					tok.set[i] = !tok.set[i]
				}
				// A negated class must not match '/'; names passed here are
				// basenames anyway, and '/' never appears in a basename.
				tok.set['/'] = false
			}
			tokens = append(tokens, tok)
		default:
			tokens = append(tokens, globToken{kind: 'c', lit: c})
		}
	}
	return tokens
}

// globMatch matches a compiled glob against a command basename with an
// O(len(pattern)*len(name)) dynamic program (no backtracking).
func globMatch(tokens []globToken, name string) bool {
	prev := make([]bool, len(name)+1)
	next := make([]bool, len(name)+1)
	prev[0] = true
	for _, tok := range tokens {
		for j := range next {
			next[j] = false
		}
		switch tok.kind {
		case '*':
			next[0] = prev[0]
			for j := 1; j <= len(name); j++ {
				next[j] = prev[j] || next[j-1]
			}
		case '?':
			for j := 1; j <= len(name); j++ {
				next[j] = prev[j-1] && name[j-1] != '/'
			}
		case '[':
			for j := 1; j <= len(name); j++ {
				next[j] = prev[j-1] && tok.set[name[j-1]]
			}
		default:
			for j := 1; j <= len(name); j++ {
				next[j] = prev[j-1] && name[j-1] == tok.lit
			}
		}
		prev, next = next, prev
	}
	return prev[len(name)]
}

// MatchPattern reports whether a validated glob pattern matches name (as a
// basename). An invalid pattern never matches.
func MatchPattern(pattern, name string) bool {
	if ValidatePattern(pattern) != "" || pattern == "" {
		return false
	}
	return globMatch(compileGlob(pattern), commandBasename(name))
}
