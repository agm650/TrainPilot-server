#!/usr/bin/env python3
"""Require a versioned, dated changelog section before publishing a tag."""
import argparse
from datetime import date
from pathlib import Path
import re


def notes(tag, text):
    if not re.fullmatch(r"v(?:0|[1-9][0-9]*)\.(?:0|[1-9][0-9]*)\.(?:0|[1-9][0-9]*)(?:-[0-9A-Za-z.-]+)?(?:\+[0-9A-Za-z.-]+)?", tag):
        raise ValueError("tag must be a v-prefixed semantic version")
    version = re.escape(tag[1:])
    match = re.search(r"^## (?:v|\[)?" + version + r"\]? - (\d{4}-\d{2}-\d{2})\s*$", text, re.M)
    if not match:
        raise ValueError("a dated changelog section for " + tag + " is required before tagging")
    date.fromisoformat(match[1])
    body = re.split(r"^## ", text[match.end():], maxsplit=1, flags=re.M)[0].strip()
    if not body:
        raise ValueError("empty release notes")
    return "# " + tag + " — " + match[1] + "\n\n" + body + "\n"


if __name__ == "__main__":
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("--tag", required=True)
    parser.add_argument("--changelog", type=Path, default=Path("CHANGELOG.md"))
    parser.add_argument("--output", type=Path, required=True)
    args = parser.parse_args()
    try:
        content = notes(args.tag, args.changelog.read_text())
        args.output.parent.mkdir(parents=True, exist_ok=True)
        args.output.write_text(content)
    except (OSError, ValueError) as error:
        parser.exit(1, str(error) + "\n")
