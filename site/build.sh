#!/usr/bin/env bash
set -euo pipefail
cd "$(dirname "$0")"

# Keep GitHub's Markdown readable. Hextra uses front matter for both
# the sidebar label and the page heading, so move the first H1 there.
page() {
  awk '
    !title && /^# / {
      title = substr($0, 3)
      sub(/^(Plugin|プラグイン): /, "", title)
      print "+++"
      print "title = \"" title "\""
      print "type = \"docs\""
      print "+++"
      next
    }
    # The Markdown image hook does not process raw HTML.
    FILENAME == "../docs/comparison.md" { gsub(/<img src="/, "<img src=\"../docs/") }
    title { print }
  ' "$1" > "content/$2"
}

rm -rf content
mkdir -p content/plugins
page ../README.md _index.md
page ../README_ja.md _index.ja.md
for file in ../docs/*.md ../docs/plugins/*.md; do
  page "$file" "${file#../docs/}"
done

for suffix in '' .ja; do
  printf '+++\ntitle = "Plugins"\ntype = "docs"\n+++\n{{< cards >}}\n' > "content/plugins/_index$suffix.md"
  for file in ../docs/plugins/*.md; do
    [[ $file == *.ja.md ]] && continue
    slug=${file##*/}
    slug=${slug%.md}
    link="$slug/"
    if [[ $suffix == .ja && ! -f content/plugins/$slug.ja.md ]]; then
      link="../../plugins/$slug/"
    fi
    printf '{{< card link="%s" title="%s" >}}\n' "$link" "$slug"
  done >> "content/plugins/_index$suffix.md"
  echo '{{< /cards >}}' >> "content/plugins/_index$suffix.md"
done
hugo "$@"
