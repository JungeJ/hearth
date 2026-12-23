#!/bin/sh
# Prints the license texts of Go and of the modules that end up in the programs (for the Docker image).
# Usage: ./licenses.sh > licenses.txt   (in this folder, with the modules downloaded)
set -eu
printf 'The Go standard library and runtime\n\n'
cat "$(go env GOROOT)/LICENSE"
go list -deps -f '{{with .Module}}{{if not .Main}}{{.Path}} {{.Version}} {{.Dir}}{{end}}{{end}}' ./cmd/hearth ./cmd/hearthctl | sort -u |
  while read -r path version dir; do
    printf '\n================================================================================\n\n%s %s\n' "$path" "$version"
    found=
    for f in "$dir"/LICENSE* "$dir"/LICENCE* "$dir"/COPYING* "$dir"/NOTICE*; do
      [ -f "$f" ] || continue
      found=1
      printf '\n'
      cat "$f"
    done
    [ -n "$found" ] || { echo "no license file: $path" >&2; exit 1; }
  done
