#!/usr/bin/env bash
set -euo pipefail
export LC_ALL=C

usage() {
    echo 'Usage: scripts/convert-legal-forms.sh [--remove-originals] FILE.pdf ...' >&2
    exit 2
}

remove_originals=false
if [[ ${1:-} == --remove-originals ]]; then
    remove_originals=true
    shift
fi
(( $# > 0 )) || usage

for tool in pdfinfo pdftotext pdftocairo xmllint; do
    command -v "$tool" >/dev/null || { echo "Required tool: $tool" >&2; exit 1; }
done

stage=
trap 'if [[ -n $stage ]]; then rm -rf -- "$stage"; fi' EXIT
for source in "$@"; do
    [[ $source == *.pdf && -f $source ]] || usage
    [[ $source == /* ]] || source=./$source
    destination=${source%.pdf}
    info=$(pdfinfo "$source")
    pages=$(awk '/^Pages:/ { print $2 }' <<< "$info")
    [[ $pages =~ ^[1-9][0-9]*$ ]] || { echo "Cannot determine page count: $source" >&2; exit 1; }
    content=$(pdftotext "$source" -)
    if [[ $content == *"If this message is not eventually replaced"* ]]; then
        echo "PDF contains an XFA fallback page: $source" >&2
        exit 1
    fi

    stage=$(mktemp -d "${destination}.tmp.XXXXXXXX")
    for ((page = 1; page <= pages; page++)); do
        printf -v name 'page-%03d.svg' "$page"
        output=$stage/$name
        pdftocairo -svg -f "$page" -l "$page" "$source" "$output"
        root=$(xmllint --nonet --xpath 'concat(local-name(/*), " ", namespace-uri(/*))' "$output")
        if [[ $root != 'svg http://www.w3.org/2000/svg' ]]; then
            echo "Invalid SVG for page $page of $source" >&2
            exit 1
        fi
    done

    if [[ -e $destination || -L $destination ]]; then
        if [[ -L $destination || ! -d $destination ]] || ! diff -qr -- "$destination" "$stage"; then
            echo "Existing output differs: $destination" >&2
            exit 1
        fi
        rm -r -- "$stage"
    else
        mv -nT -- "$stage" "$destination"
        [[ ! -d $stage ]] || { echo "Output appeared during conversion: $destination" >&2; exit 1; }
    fi
    stage=
    printf '%s (%s pages)\n' "$destination" "$pages"
done

if "$remove_originals"; then
    rm -- "$@"
fi
