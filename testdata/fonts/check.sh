#!/usr/bin/env bash
set -euo pipefail
revision=4859dc27cc62ea4d523425d33e984979ce1d8702
base="https://raw.githubusercontent.com/gosuda/DalGona/$revision/internal/dalgona/gui/platform/fontfaces"
dir=$(mktemp -d)
trap 'rm -rf "$dir"' EXIT
cp testdata/fonts/SHA256SUMS "$dir"
for face in STIXTwoMath-Regular.otf HankenGrotesk-400.ttf Pretendard-400.otf; do
    curl -fsSL --retry 3 --max-time 90 "$base/$face" -o "$dir/$face"
done
(cd "$dir" && sha256sum --check --strict SHA256SUMS)
tests='TestBundledSTIXTwoMathAppliesItsTables|TestTextFontMeasuresEmptyTextAsNothing|TestTextFontFallsBackToTheHangulFace'
MARKSANI_FONT_DIR="$dir" go test -race -count=1 -json -run "^($tests)$" ./math | tee "$dir/results"
jq -es --arg tests "$tests" '
    [.[] | select(.Action == "pass" and .Test != null) | .Test] | sort == ($tests | split("|") | sort)
' "$dir/results" >/dev/null
