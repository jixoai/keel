#!/bin/zsh
# Negative control for issue #258: for each of the four call sites, disable the
# shared bound, run that package's refusal test (EXPECTED: FAIL with the
# expansion), restore the bound, run it again (EXPECTED: PASS). The transcript is
# captured verbatim so a reviewer can see each failure come back and go away.
#
# Disabling means removing the whole `if err := numbound.CheckValue(...)` block
# from the file: the bound is what the refusal test asserts on, so without it the
# test must fail on its own budget/error-length assertion rather than on a
# compile error. The import stays used via `_ = numbound.CheckValue`.
set -u
# evidence/ -> keel-number-bound-shared/ -> changes/ -> openspec/ -> repo root
cd "${0:A:h}/../../../.." || exit 1
echo "cwd=$(pwd)"
go version

BACKUP_DIR=$(mktemp -d) || exit 1
# guard_off <file>: remove every CheckValue guard block, record the original.
guard_off() {
  local file="$1"
  local back="$BACKUP_DIR/$(print -n -- "$file" | tr '/' '_')"
  cp "$file" "$back"
  print -r -- "$back::$file" >> "$BACKUP_DIR/list"
  python3 - "$file" <<'PY'
import sys
path = sys.argv[1]
lines = open(path).read().splitlines(keepends=True)
out, removed, i = [], 0, 0
while i < len(lines):
    if "if err := numbound.CheckValue(" in lines[i]:
        indent = lines[i][: len(lines[i]) - len(lines[i].lstrip())]
        i += 1
        while i < len(lines) and lines[i].rstrip("\n") != indent + "}":
            i += 1
        i += 1  # skip the closing brace
        out.append(f"{indent}// NEGATIVE CONTROL: bound removed.\n")
        out.append(f"{indent}_ = numbound.CheckValue\n")
        removed += 1
        continue
    out.append(lines[i])
    i += 1
if removed == 0:
    raise SystemExit(f"no CheckValue guard found in {path}")
open(path, "w").write("".join(out))
print(f"removed {removed} guard(s) from {path}")
PY
}

guard_on() {
  local file="$1"
  cp "$BACKUP_DIR/$(print -n -- "$file" | tr '/' '_')" "$file"
}

expect_fail() {
  local label="$1"
  shift
  echo "--- $label with the bound removed (EXPECTED: FAIL on its own budget/length assertion)"
  "$@" 2>&1 | tail -40
}

expect_pass() {
  local label="$1"
  shift
  echo "--- $label restored (EXPECTED: PASS)"
  "$@" 2>&1 | tail -30
}

echo
echo "=============================================================="
echo " 1/4 agenttool: registry.go (plugin schema + model arguments)"
echo "=============================================================="
echo "--- guards present on the committed tree"
grep -n "numbound.CheckValue" internal/agenttool/registry.go

echo
echo "--- NEGATIVE CONTROL: remove both guards"
guard_off internal/agenttool/registry.go
grep -n "NEGATIVE CONTROL" internal/agenttool/registry.go
go build ./internal/agenttool/ || { echo "BUILD FAILED"; exit 1; }
expect_fail "agenttool refusal tests" go test ./internal/agenttool -run 'TestPluginSchemaWithAmplifyingLiteralIsRefused|TestArgumentsWithAmplifyingLiteralAreRefused' -count=1 -v

echo
echo "--- restore the bound"
guard_on internal/agenttool/registry.go
grep -c "NEGATIVE CONTROL" internal/agenttool/registry.go
go build ./internal/agenttool/ || { echo "BUILD FAILED"; exit 1; }
expect_pass "agenttool refusal tests" go test ./internal/agenttool -run 'TestPluginSchemaWithAmplifyingLiteralIsRefused|TestArgumentsWithAmplifyingLiteralAreRefused' -count=1 -v

echo
echo "=============================================================="
echo " 2/4 durable: tool.go (schema + arguments) and structured.go"
echo "=============================================================="
echo "--- guards present"
grep -n "numbound.CheckValue" internal/durable/tool.go internal/durable/structured.go

echo
echo "--- NEGATIVE CONTROL: remove all three durable guards"
guard_off internal/durable/tool.go
guard_off internal/durable/structured.go
grep -n "NEGATIVE CONTROL" internal/durable/tool.go internal/durable/structured.go
go build ./internal/durable/ || { echo "BUILD FAILED"; exit 1; }
expect_fail "durable refusal tests" go test ./internal/durable -run 'TestToolParametersSchemaWithAmplifyingLiteralIsRefused|TestToolArgumentsWithAmplifyingLiteralAreRefused|TestStructuredOutputSchemaWithAmplifyingLiteralIsRefused|TestStructuredOutputValueWithAmplifyingLiteralIsRefused' -count=1 -v

echo
echo "--- restore the bound"
guard_on internal/durable/tool.go
guard_on internal/durable/structured.go
grep -c "NEGATIVE CONTROL" internal/durable/tool.go internal/durable/structured.go
go build ./internal/durable/ || { echo "BUILD FAILED"; exit 1; }
expect_pass "durable refusal tests" go test ./internal/durable -run 'TestToolParametersSchemaWithAmplifyingLiteralIsRefused|TestToolArgumentsWithAmplifyingLiteralAreRefused|TestStructuredOutputSchemaWithAmplifyingLiteralIsRefused|TestStructuredOutputValueWithAmplifyingLiteralIsRefused' -count=1 -v

echo
echo "=============================================================="
echo " 3/4 modelprovider: validate.go compileInlineSchema"
echo "=============================================================="
echo "--- guard present"
grep -n "numbound.CheckValue" internal/modelprovider/validate.go

echo
echo "--- NEGATIVE CONTROL: remove the guard"
guard_off internal/modelprovider/validate.go
grep -n "NEGATIVE CONTROL" internal/modelprovider/validate.go
go build ./internal/modelprovider/ || { echo "BUILD FAILED"; exit 1; }
expect_fail "modelprovider refusal tests" go test ./internal/modelprovider -run 'TestInlineConfigSchemaWithAmplifyingLiteralIsRefused|TestSchemaSetDocumentWithAmplifyingLiteralIsRefused' -count=1 -v

echo
echo "--- restore the bound"
guard_on internal/modelprovider/validate.go
grep -c "NEGATIVE CONTROL" internal/modelprovider/validate.go
go build ./internal/modelprovider/ || { echo "BUILD FAILED"; exit 1; }
expect_pass "modelprovider refusal tests" go test ./internal/modelprovider -run 'TestInlineConfigSchemaWithAmplifyingLiteralIsRefused|TestSchemaSetDocumentWithAmplifyingLiteralIsRefused' -count=1 -v

echo
echo "=============================================================="
echo " 4/4 numbound: the bound itself (value scale, not a byte cap)"
echo "=============================================================="
echo "--- NEGATIVE CONTROL: restore the retracted 64-byte literal cap"
cp internal/numbound/numbound.go "$BACKUP_DIR/internal_numbound_numbound.go"
print -r -- "$BACKUP_DIR/internal_numbound_numbound.go::internal/numbound/numbound.go" >> "$BACKUP_DIR/list"
python3 - <<'PY'
path = "internal/numbound/numbound.go"
src = open(path).read()
needle = """func CheckLiteral(literal string) error {
\tviolation := Inspect(literal)"""
if needle not in src:
    raise SystemExit("CheckLiteral not found")
src = src.replace(needle, """func CheckLiteral(literal string) error {
\t// NEGATIVE CONTROL: the retracted 64-byte literal cap (PR #255 P1), so the
\t// value-scale assertions fail on schema-valid long spellings.
\tif len(literal) > 64 {
\t\treturn fmt.Errorf("number literal too long")
\t}
\tviolation := Inspect(literal)""", 1)
open(path, "w").write(src)
PY
grep -n "NEGATIVE CONTROL" internal/numbound/numbound.go
go build ./internal/numbound/ || { echo "BUILD FAILED"; exit 1; }
expect_fail "numbound value-scale test" go test ./internal/numbound -run 'TestCheckLiteralMeasurementIsValueScale' -count=1 -v

echo
echo "--- restore the value-scale check"
guard_on internal/numbound/numbound.go
grep -c "NEGATIVE CONTROL" internal/numbound/numbound.go
go build ./internal/numbound/ || { echo "BUILD FAILED"; exit 1; }
expect_pass "numbound value-scale test" go test ./internal/numbound -run 'TestCheckLiteralMeasurementIsValueScale' -count=1 -v

echo
echo "=============================================================="
echo " final: every guard back, full gate"
echo "=============================================================="
grep -c "NEGATIVE CONTROL" internal/agenttool/registry.go internal/durable/tool.go internal/durable/structured.go internal/modelprovider/validate.go internal/numbound/numbound.go
go build ./... || { echo "BUILD FAILED"; exit 1; }
go test ./internal/numbound ./internal/modelkind ./internal/agenttool ./internal/durable ./internal/modelprovider -count=1 2>&1
echo "exit=$?"
rm -rf "$BACKUP_DIR"
