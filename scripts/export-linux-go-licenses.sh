#!/bin/sh
set -eu

binary=$1
destination=$2

copy_licenses() {
    mkdir -p "$2"
    found=false
    for file in "$1"/*; do
        [ -f "$file" ] || continue
        name=$(basename "$file" | tr '[:lower:]' '[:upper:]')
        case "$name" in
            LICENSE|LICENSE[-._]*|LICENCE|LICENCE[-._]*|COPYING|COPYING[-._]*|NOTICE|NOTICE[-._]*|PATENTS|PATENTS[-._]*|COPYRIGHT|COPYRIGHT[-._]*)
                cp "$file" "$2/"
                found=true
                ;;
        esac
    done
    if [ "$found" = false ]; then
        printf 'No license files found: %s\n' "$1" >&2
        exit 1
    fi
}

mkdir -p "$destination"
go version -m "$binary" > "$destination/go-build-info.txt"
go list -m -f '{{.Path}}@{{.Version}}|{{.Dir}}' all > /tmp/talon-module-paths
awk '$1 == "dep" {print $2 "@" $3}' "$destination/go-build-info.txt" > /tmp/talon-linked-modules
copy_licenses "$(go env GOROOT)" "$destination/go/runtime"
while IFS= read -r module; do
    directory=$(awk -F'|' -v target="$module" '$1 == target { print $2; exit }' /tmp/talon-module-paths)
    [ -n "$directory" ]
    folder=$(printf '%s' "$module" | sed 's|/|__|g')
    copy_licenses "$directory" "$destination/go/$folder"
done < /tmp/talon-linked-modules
