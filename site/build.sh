#!/usr/bin/env bash
set -euo pipefail
cd "$(dirname "$0")"

# Keep GitHub's Markdown readable. Hextra uses front matter for both
# the sidebar label and the page heading, so move the first H1 there.
page() {
  awk -v weight="${3:-0}" -v label="${4:-}" '
    !title && /^# / {
      title = substr($0, 3)
      sub(/^(Plugin|プラグイン): /, "", title)
      print "+++"
      print "title = \"" title "\""
      if (weight) print "weight = " weight
      if (label) print "linkTitle = \"" label "\""
      print "type = \"docs\""
      print "+++"
      next
    }
    # The Markdown image hook does not process raw HTML.
    FILENAME == "../docs/comparison.md" { gsub(/<img src="/, "<img src=\"../docs/") }
    FILENAME == "../docs/comparison.ja.md" { gsub(/<img src="/, "<img src=\"../../docs/") }
    title { print }
  ' "$1" > "content/$2"
}

# Non-rendering sections give Hextra sidebar headings without adding
# empty articles to the previous/next navigation.
separator() {
  mkdir -p "content/$1"
  cat > "content/$1/_index$2.md" <<EOF
+++
title = "$3"
weight = $4
sidebar.separator = true
build.render = "never"
+++
EOF
}

rm -rf content
mkdir -p content/plugins
page ../README.md _index.md
page ../README_ja.md _index.ja.md
separator users "" "User guide" 1
separator users .ja "利用者向け" 1
separator developers "" "Developer guide" 50
separator developers .ja "開発者向け" 50

for file in ../docs/*.md ../docs/plugins/*.md; do
  target=${file#../docs/}
  case "$target" in
    quickstart.*) page "$file" "$target" 5 ;;
    configuration.*) page "$file" "$target" 10 ;;
    migration-to-go.md) page "$file" "$target" 30 "Migration guide" ;;
    migration-to-go.ja.md) page "$file" "$target" 30 "移行ガイド" ;;
    comparison.*) page "$file" "$target" 40 ;;
    architecture.*) page "$file" "$target" 60 ;;
    github-api-data-sources.md) page "$file" "$target" 70 "GitHub data sources" ;;
    github-api-data-sources.ja.md) page "$file" "$target" 70 "GitHub のデータ取得" ;;
    rendering.*) page "$file" "$target" 80 ;;
    scope.*) page "$file" "$target" 90 ;;
    wasm-plugins.md) page "$file" "$target" 85 "WASM plugins" ;;
    wasm-plugins.ja.md) page "$file" "$target" 85 "WASM プラグイン" ;;
    *) page "$file" "$target" ;;
  esac
done

for suffix in '' .ja; do
  title=Plugins
  if [[ $suffix == .ja ]]; then title=プラグイン; fi
  printf '+++\ntitle = "%s"\nweight = 20\ntype = "docs"\n+++\n{{< cards >}}\n' "$title" > "content/plugins/_index$suffix.md"
  for file in ../docs/plugins/*.md; do
    [[ $file == *.ja.md ]] && continue
    slug=${file##*/}
    slug=${slug%.md}
    printf '{{< card link="%s" title="%s" >}}\n' "$slug/" "$slug"
  done >> "content/plugins/_index$suffix.md"
  echo '{{< /cards >}}' >> "content/plugins/_index$suffix.md"
done
hugo "$@"
