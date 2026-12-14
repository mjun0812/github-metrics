"""Check the published paths, language menus and local links after a Hugo build."""

from html.parser import HTMLParser
from pathlib import Path
from urllib.parse import unquote, urljoin, urlsplit

SITE = Path(__file__).resolve().parent
PUBLIC = SITE / "public"
DOCS = SITE.parent / "docs"
BASE = urlsplit("https://mjun0812.github.io/github-metrics/")


class Page(HTMLParser):
    def __init__(self, path):
        super().__init__()
        self.anchors = set()
        self.links = set()
        self.languages = set()
        self.cards = set()
        self.feed(path.read_text(encoding="utf-8"))
        self.close()

    def handle_starttag(self, tag, attrs):
        attrs = dict(attrs)
        if "id" in attrs:
            self.anchors.add(attrs["id"])
        if tag == "a" and "name" in attrs:
            self.anchors.add(attrs["name"])
        if tag in ("a", "link", "img", "script"):
            link = attrs.get("href") or attrs.get("src")
            if link:
                self.links.add(link)
                if attrs.get("role") == "menuitem":
                    self.languages.add(link)
                if "hextra-card" in attrs.get("class", "").split():
                    self.cards.add(link)


def check():
    pages = {path: Page(path) for path in PUBLIC.rglob("*.html")}
    routes = {"", "plugins/"}
    for directory in (DOCS, DOCS / "plugins"):
        for path in directory.glob("*.md"):
            stem = path.stem.removesuffix(".ja")
            other = stem + (".md" if path.name.endswith(".ja.md") else ".ja.md")
            if not path.with_name(other).is_file():
                yield f"{path.name}: missing {other}"
            routes.add(str(path.relative_to(DOCS).with_name(stem)) + "/")

    for prefix, other in [("", "ja/"), ("ja/", "")]:
        index = PUBLIC / prefix / "plugins/index.html"
        if index in pages:
            base = BASE.geturl() + prefix
            expected = {base + route for route in routes if route.startswith("plugins/") and route != "plugins/"}
            actual = {urljoin(base + "plugins/", link) for link in pages[index].cards}
            for target in sorted(expected ^ actual):
                yield f"{index}: {'missing' if target in expected else 'unexpected'} plugin card {target}"

        for route in sorted(routes):
            path = PUBLIC / prefix / route / "index.html"
            switch = BASE.path + other + route
            if path not in pages:
                yield f"missing page: {path}"
            elif switch not in pages[path].languages:
                yield f"{path}: missing language switch to {switch}"

    for path, page in pages.items():
        source = path.relative_to(PUBLIC)
        for link in sorted(page.links):
            url = urlsplit(urljoin(BASE.geturl() + str(source), link))
            if url.netloc != BASE.netloc:
                continue
            if not url.path.startswith(BASE.path):
                yield f"{source}: link outside project {link}"
                continue
            target = PUBLIC / unquote(url.path.removeprefix(BASE.path))
            if target.is_dir():
                target /= "index.html"
            if not target.is_file():
                yield f"{source}: missing link target {link}"
            elif url.fragment and target in pages and unquote(url.fragment) not in pages[target].anchors:
                yield f"{source}: missing anchor {link}"


if __name__ == "__main__":
    errors = list(check())
    if errors:
        raise SystemExit("\n".join(errors))
