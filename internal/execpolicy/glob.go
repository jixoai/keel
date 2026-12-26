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

// SampleMatches returns a bounded deterministic set of concrete command names
// matching a validated glob pattern, used by loosening detection alongside
// PatternDifference. Every printable member of a character class participates
// (bounded per class), '*' and '?' vary over minimal/alternate characters, and
// the cartesian product is bounded to 64 names. An invalid pattern yields nil.
func SampleMatches(pattern string) []string {
	tokens := compileGlob(pattern)
	if tokens == nil {
		return nil
	}
	type choice struct {
		options []string
	}
	choices := make([]choice, 0, len(tokens))
	for _, tok := range tokens {
		switch tok.kind {
		case '*':
			choices = append(choices, choice{options: []string{"", "a", "b"}})
		case '?':
			choices = append(choices, choice{options: []string{"a", "b"}})
		case '[':
			members := make([]string, 0, 32)
			for ch := 0x21; ch < 0x7f && len(members) < 32; ch++ {
				if tok.set[byte(ch)] && byte(ch) != '/' {
					members = append(members, string(byte(ch)))
				}
			}
			if len(members) == 0 {
				choices = append(choices, choice{options: []string{""}})
			} else {
				choices = append(choices, choice{options: members})
			}
		default:
			choices = append(choices, choice{options: []string{string(tok.lit)}})
		}
	}
	seen := map[string]bool{}
	out := make([]string, 0, 16)
	add := func(name string) {
		if name == "" || len(name) > MaxNameBytes || seen[name] || len(out) >= 64 {
			return
		}
		seen[name] = true
		out = append(out, name)
	}
	// Bounded explicit generation: one pass over the cartesian product with a
	// per-choice option cap. Choices with literal text contribute one option.
	var expand func(index int, prefix string, budget *int)
	expand = func(index int, prefix string, budget *int) {
		if len(out) >= 64 || *budget <= 0 {
			return
		}
		if index == len(choices) {
			*budget--
			add(prefix)
			return
		}
		for _, option := range choices[index].options {
			if len(prefix)+len(option) > MaxNameBytes {
				continue
			}
			expand(index+1, prefix+option, budget)
		}
	}
	// Bound the expansion so a pattern with many wildcards does not explode:
	// the budget is generous for typical rule shapes and deterministic.
	budget := 256
	expand(0, "", &budget)
	return out
}

// globBitset is a set of NFA token positions (a pattern is at most 64 bytes, so
// at most 65 positions including the accept state).
type globBitset struct {
	w [2]uint64
}

func (b *globBitset) set(index int) {
	if index < 64 {
		b.w[0] |= 1 << uint(index)
		return
	}
	b.w[1] |= 1 << uint(index-64)
}

func (b globBitset) has(index int) bool {
	if index < 64 {
		return b.w[0]&(1<<uint(index)) != 0
	}
	return b.w[1]&(1<<uint(index-64)) != 0
}

func (b globBitset) empty() bool { return b.w[0] == 0 && b.w[1] == 0 }

func (b globBitset) or(other globBitset) globBitset {
	return globBitset{w: [2]uint64{b.w[0] | other.w[0], b.w[1] | other.w[1]}}
}

// globClosure adds the skip transition of every star token: a state at a '*'
// token can also continue to the following token without consuming a char.
func globClosure(tokens []globToken, state globBitset) globBitset {
	for index := 0; index < len(tokens); index++ {
		if state.has(index) && tokens[index].kind == '*' {
			state.set(index + 1)
		}
	}
	return state
}

func globStart(tokens []globToken) globBitset {
	var state globBitset
	state.set(0)
	return globClosure(tokens, state)
}

func globStep(tokens []globToken, state globBitset, c byte) globBitset {
	var next globBitset
	for index := 0; index <= len(tokens); index++ {
		if !state.has(index) {
			continue
		}
		if index == len(tokens) {
			continue
		}
		tok := tokens[index]
		switch tok.kind {
		case '*':
			if c != '/' {
				next.set(index)
			}
		case '?':
			if c != '/' {
				next.set(index + 1)
			}
		case '[':
			if tok.set[c] {
				next.set(index + 1)
			}
		default:
			if tok.lit == c {
				next.set(index + 1)
			}
		}
	}
	return globClosure(tokens, next)
}

func globAccepts(tokens []globToken, state globBitset) bool {
	return state.has(len(tokens))
}

// patternAlphabet builds an exact representative alphabet for two compiled
// patterns: every printable non-separator byte is grouped by its behavior
// across all tokens (class membership and literal equality), and one byte per
// group is kept. Two classes that differ on some byte therefore always yield a
// distinguishing character, while the alphabet stays small.
func patternAlphabet(tokensA, tokensB []globToken) []byte {
	all := make([]globToken, 0, len(tokensA)+len(tokensB))
	all = append(all, tokensA...)
	all = append(all, tokensB...)
	seen := make(map[string]bool, 64)
	out := make([]byte, 0, 64)
	for c := 0x21; c < 0x7f; c++ {
		if byte(c) == '/' {
			continue
		}
		sig := make([]byte, 0, len(all))
		for _, tok := range all {
			switch tok.kind {
			case '[':
				if tok.set[byte(c)] {
					sig = append(sig, 1)
				} else {
					sig = append(sig, 0)
				}
			case 'c':
				if tok.lit == byte(c) {
					sig = append(sig, 1)
				} else {
					sig = append(sig, 0)
				}
			default:
				// '*' and '?' accept every non-separator byte: same behavior for
				// all printable candidates, so they add no distinction.
				sig = append(sig, 1)
			}
		}
		key := string(sig)
		if seen[key] {
			continue
		}
		seen[key] = true
		out = append(out, byte(c))
	}
	return out
}

// PatternDifference returns a bounded deterministic set of command names that
// match want but do NOT match notWant (a language-difference witness). It is a
// product search over the two determinized glob automata: each transition
// consumes one printable character, and the shortest accepted witness is
// returned (plus a few alternatives). An empty result means language(want) is a
// subset of language(notWant) as far as the bounded search can prove; callers
// combine it with sampling. The search is bounded (depth maxDepth <= 72,
// maxStates = 6000), so an empty result is not a proof of language inclusion in
// the worst case, only the absence of a witness within those bounds. Invalid
// patterns yield nil.
func PatternDifference(want, notWant string) []string {
	wantTokens := compileGlob(want)
	if wantTokens == nil {
		return nil
	}
	var (
		notTokens []globToken
		notValid  = ValidatePattern(notWant) == ""
		startWant = globStart(wantTokens)
		startNot  globBitset
		alphabet  []byte
	)
	notTokens = compileGlob(notWant)
	if notValid && notTokens != nil {
		startNot = globStart(notTokens)
		alphabet = patternAlphabet(wantTokens, notTokens)
	} else {
		alphabet = patternAlphabet(wantTokens, nil)
	}
	witnessKey := func(s diffState) [4]uint64 {
		return [4]uint64{s.want.w[0], s.want.w[1], s.not.w[0], s.not.w[1]}
	}
	start := diffState{want: startWant, not: startNot}
	seen := map[[4]uint64]bool{witnessKey(start): true}
	queue := []diffState{start}
	results := make([]string, 0, 4)
	maxDepth := len(wantTokens) + len(notTokens) + 4
	if maxDepth < 8 {
		maxDepth = 8
	}
	if maxDepth > 72 {
		maxDepth = 72
	}
	const maxStates = 6000
	acceptsDifference := func(state diffState) bool {
		return globAccepts(wantTokens, state.want) && (notTokens == nil || !globAccepts(notTokens, state.not))
	}
	record := func(path string) bool {
		if path == "" || len(path) > MaxNameBytes || containsString(results, path) {
			return len(results) >= 4
		}
		results = append(results, path)
		return len(results) >= 4
	}
	for len(queue) > 0 && len(seen) < maxStates && len(results) < 4 {
		current := queue[0]
		queue = queue[1:]
		if len(current.path) >= maxDepth {
			continue
		}
		for _, c := range alphabet {
			next := diffState{
				want: globStep(wantTokens, current.want, c),
				path: current.path + string(c),
			}
			if notTokens != nil {
				next.not = globStep(notTokens, current.not, c)
			}
			if next.want.empty() {
				continue
			}
			// Test acceptance before deduplicating by state pair: a
			// self-looping star pair (e.g. "*" vs "*[a-z]") can accept a
			// non-empty witness while returning to the already-seen start
			// pair, so pruning first would drop every witness.
			if acceptsDifference(next) && record(next.path) {
				break
			}
			key := witnessKey(next)
			if seen[key] {
				continue
			}
			seen[key] = true
			queue = append(queue, next)
		}
	}
	return results
}

// diffState is one product-automaton search node: the want-language state, the
// notWant-language state and the concrete path consumed so far.
type diffState struct {
	want, not globBitset
	path      string
}

func containsString(values []string, target string) bool {
	for _, value := range values {
		if value == target {
			return true
		}
	}
	return false
}
