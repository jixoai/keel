#!/bin/zsh
# Negative control for issue #169: revert the bound, run the refusal tests,
# restore the bound, run them again. The transcript is captured verbatim so a
# reviewer can see the failure come back and go away.
set -u
# evidence/ -> keel-model-number-bound/ -> changes/ -> openspec/ -> repo root
cd "${0:A:h}/../../../.." || exit 1
echo "cwd=$(pwd)"
test -f internal/modelkind/document.go || { echo "wrong cwd: internal/modelkind missing"; exit 1; }

echo "=== 0. working tree state (fix must be present before we start)"
grep -n "checkNumberLiteralBounds(raw)" internal/modelkind/document.go
grep -n "refuseUnboundedNumbers(document, false)" internal/modelkind/schema.go

echo
echo "=== 1. NEGATIVE CONTROL: remove the bound from integralLiteral"
cp internal/modelkind/document.go /tmp/keel-doc-bound.bak
python3 - <<'PY'
p = 'internal/modelkind/document.go'
src = open(p).read()
old = '''func integralLiteral(number json.Number) (literal string, integral bool, err error) {
\traw := number.String()
\tif err := checkNumberLiteralBounds(raw); err != nil {
\t\treturn "", false, err
\t}
\trational, ok := new(big.Rat).SetString(raw)
\tif !ok || !rational.IsInt() {
\t\treturn "", false, nil
\t}
\tinteger := rational.Num().String()
\tif digits := len(strings.TrimPrefix(integer, "-")); digits > maxIntegralDigits {
\t\treturn "", false, fmt.Errorf(
\t\t\t"number literal %s expands to %d digits, above the %d-digit limit for a model document integer",
\t\t\ttruncateNumberLiteral(raw), digits, maxIntegralDigits)
\t}
\treturn integer, true, nil
}'''
new = '''func integralLiteral(number json.Number) (literal string, integral bool, err error) {
\traw := number.String()
\t// NEGATIVE CONTROL: bounds removed.
\trational, ok := new(big.Rat).SetString(raw)
\tif !ok || !rational.IsInt() {
\t\treturn "", false, nil
\t}
\treturn rational.Num().String(), true, nil
}'''
assert old in src, "bounded integralLiteral not found; is the fix applied?"
open(p, 'w').write(src.replace(old, new))
PY
cp internal/modelkind/schema.go /tmp/keel-schema-bound.bak
python3 - <<'PY'
p = 'internal/modelkind/schema.go'
src = open(p).read()
old = '''\tif err := refuseUnboundedNumbers(document, false); err != nil {
\t\treturn fmt.Errorf("model document: %w", err)
\t}'''
assert old in src, "schema guard not found; is the fix applied?"
open(p, 'w').write(src.replace(old, '\t// NEGATIVE CONTROL: schema guard removed.'))
PY

go build ./internal/modelkind/ || exit 1
echo
echo "=== 2. refusal tests with the bound removed (EXPECTED: FAIL with the huge values)"
go test ./internal/modelkind/ -run 'TestExponentLiteralIsRefusedWithAShortError|TestOversizedLiteralIsRefused|TestExpandedIntegerIsRefused|TestUnboundedExponentIsRefusedOnTheSchemaPath|TestRefusedNumberAllocationsAreBounded' -count=1 2>&1
echo "exit=$?"

echo
echo "=== 3. restore the bound"
cp /tmp/keel-doc-bound.bak internal/modelkind/document.go
cp /tmp/keel-schema-bound.bak internal/modelkind/schema.go
grep -c "NEGATIVE CONTROL" internal/modelkind/document.go internal/modelkind/schema.go
go build ./internal/modelkind/ || exit 1

echo
echo "=== 4. same tests with the bound restored (EXPECTED: PASS)"
go test ./internal/modelkind/ -run 'TestExponentLiteralIsRefusedWithAShortError|TestOversizedLiteralIsRefused|TestExpandedIntegerIsRefused|TestUnboundedExponentIsRefusedOnTheSchemaPath|TestRefusedNumberAllocationsAreBounded' -count=1 -v 2>&1 | tail -60
