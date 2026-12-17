#!/bin/sh
set -eu

destination=${1:?Pass the directory for the runtime license bundle.}
package_list=$(mktemp)
trap 'rm -f "$package_list"' EXIT

goroot=$(go env GOROOT)
# Use the same dependency set as the server executable.
go list -deps -f '{{if .Goroot}}go-toolchain{{"\t"}}-{{"\t"}}{{.Dir}}{{else if .Module}}{{if not .Module.Main}}{{.Module.Path}}{{"\t"}}{{.Module.Dir}}{{"\t"}}{{.Dir}}{{end}}{{end}}' ./cmd/transcriber-server > "$package_list"

tab=$(printf '\t')
while IFS="$tab" read -r module root package_dir; do
    [ -n "$module" ] || continue
    if [ "$module" = go-toolchain ]; then
        root=$goroot
        output="$destination/go-toolchain"
    else
        output="$destination/go/$module"
    fi
    case "$package_dir" in
        "$root"|"$root"/*) ;;
        *) printf 'Package directory is outside the root for %s.\n' "$module" >&2; exit 1 ;;
    esac

    licensed=false
    dir=$package_dir
    while :; do
        relative=${dir#"$root"}
        target="$output$relative"
        for path in "$dir"/LICENSE* "$dir"/LICENCE* "$dir"/COPYING* \
                    "$dir"/license* "$dir"/licence* "$dir"/copying* \
                    "$dir"/COPYRIGHT* "$dir"/NOTICE* "$dir"/PATENTS* "$dir"/AUTHORS*; do
            if [ ! -s "$path" ] || [ ! -f "$path" ]; then
                continue
            fi
            case "${path##*/}" in
                LICENSE*|LICENCE*|COPYING*|license*|licence*|copying*) licensed=true ;;
            esac
            mkdir -p "$target"
            cp -f "$path" "$target/"
        done
        [ "$dir" != "$root" ] || break
        dir=${dir%/*}
    done
    if [ "$licensed" = false ]; then
        printf 'No license file found for %s (%s).\n' "$module" "$package_dir" >&2
        exit 1
    fi
done < "$package_list"
