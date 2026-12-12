#!/usr/bin/env python3
"""Unit and workflow regression tests for update-repo-charts."""

from __future__ import annotations

import importlib.util
import json
import tempfile
import unittest
from pathlib import Path


SCRIPT_PATH = Path(__file__).resolve().with_name("update-repo-charts.py")
WORKFLOW_PATH = Path(__file__).resolve().parents[3] / ".github/workflows/update-repo-charts.yml"

SPEC = importlib.util.spec_from_file_location("update_repo_charts", SCRIPT_PATH)
assert SPEC is not None and SPEC.loader is not None
MODULE = importlib.util.module_from_spec(SPEC)
SPEC.loader.exec_module(MODULE)


def make_graphql_page(nodes: list[dict]) -> dict:
    return {
        "data": {
            "repository": {
                "pullRequests": {
                    "pageInfo": {"hasNextPage": False, "endCursor": None},
                    "nodes": nodes,
                }
            }
        }
    }


def make_pr_node(login: str | None, typename: str = "User") -> dict:
    if login is None:
        return {"author": None}
    return {
        "author": {
            "__typename": typename,
            "login": login,
            "avatarUrl": f"https://avatars.githubusercontent.com/u/{login}",
            "url": f"https://github.com/{login}",
        }
    }


class LoadMergedPullRequestAuthorsTests(unittest.TestCase):
    def _write_json(self, payload: object) -> Path:
        handle = tempfile.NamedTemporaryFile("w", suffix=".json", encoding="utf-8", delete=False)
        self.addCleanup(lambda: Path(handle.name).unlink(missing_ok=True))
        with handle:
            json.dump(payload, handle)
        return Path(handle.name)

    def test_aggregates_more_than_1000_prs_across_paginated_graphql_pages(self) -> None:
        pages: list[dict] = []
        for page_index in range(12):
            nodes: list[dict] = []
            for item_index in range(100):
                if page_index < 10:
                    nodes.append(make_pr_node("recent-user"))
                else:
                    login = f"early-user-{item_index % 4}"
                    nodes.append(make_pr_node(login))
            pages.append(make_graphql_page(nodes))

        payload_path = self._write_json(pages)
        authors = MODULE.load_merged_pull_request_authors(payload_path)

        counts = {author["login"]: author["contributions"] for author in authors}
        self.assertEqual(counts["recent-user"], 1000)
        for index in range(4):
            self.assertEqual(counts[f"early-user-{index}"], 50)
        self.assertEqual(sum(counts.values()), 1200)

    def test_filters_non_user_and_null_authors_and_maps_fields(self) -> None:
        pages = [
            make_graphql_page(
                [
                    make_pr_node("alice", "User"),
                    make_pr_node("github-actions", "Bot"),
                    make_pr_node("ghost-mannequin", "Mannequin"),
                    make_pr_node("some-org", "Organization"),
                    make_pr_node(None),
                    {"author": {"__typename": "User", "login": ""}},
                ]
            )
        ]

        payload_path = self._write_json(pages)
        authors = MODULE.load_merged_pull_request_authors(payload_path)

        self.assertEqual(
            authors,
            [
                {
                    "login": "alice",
                    "avatar_url": "https://avatars.githubusercontent.com/u/alice",
                    "html_url": "https://github.com/alice",
                    "contributions": 1,
                }
            ],
        )

    def test_sorts_deterministically_by_contributions_desc_then_login_case_insensitive(self) -> None:
        pages = [
            make_graphql_page(
                [
                    make_pr_node("zeta"),
                    make_pr_node("Alpha"),
                    make_pr_node("beta"),
                    make_pr_node("top-user"),
                    make_pr_node("top-user"),
                ]
            )
        ]

        payload_path = self._write_json(pages)
        authors = MODULE.load_merged_pull_request_authors(payload_path)

        self.assertEqual(
            [author["login"] for author in authors],
            ["top-user", "Alpha", "beta", "zeta"],
        )

    def test_accepts_single_page_dict_payload(self) -> None:
        page = make_graphql_page([make_pr_node("solo"), make_pr_node("solo")])

        payload_path = self._write_json(page)
        authors = MODULE.load_merged_pull_request_authors(payload_path)

        self.assertEqual(len(authors), 1)
        self.assertEqual(authors[0]["login"], "solo")
        self.assertEqual(authors[0]["contributions"], 2)

    def test_raises_on_graphql_errors_or_malformed_payload(self) -> None:
        error_path = self._write_json([{"errors": [{"message": "API rate limit exceeded"}]}])
        with self.assertRaises(ValueError):
            MODULE.load_merged_pull_request_authors(error_path)

        malformed_path = self._write_json([{"data": {"repository": None}}])
        with self.assertRaises(ValueError):
            MODULE.load_merged_pull_request_authors(malformed_path)

    def test_workflow_uses_graphql_pagination_without_search_issues_cap(self) -> None:
        workflow_text = WORKFLOW_PATH.read_text(encoding="utf-8")
        self.assertIn("gh api graphql --paginate --slurp", workflow_text)
        self.assertIn("pullRequests(states: MERGED", workflow_text)
        self.assertNotIn("search/issues", workflow_text)


if __name__ == "__main__":
    unittest.main()
