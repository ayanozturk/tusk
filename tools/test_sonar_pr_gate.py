"""Test exact-head Sonar acceptance and failure modes without network access."""
import unittest
from unittest.mock import Mock, patch
from urllib.error import URLError

from sonar_pr_gate import (
    AnalysisPending,
    AnalysisRejected,
    PullRequestHead,
    evaluate,
    fetch_json,
    pull_request_head,
    wait_for_analysis,
)


HEAD = PullRequestHead(29, "a" * 40, "main")


def analysis(sha=HEAD.sha, base=HEAD.base, quality="OK", smells=0, date="2026-12-30T10:28:03+0000"):
    return {"pullRequests": [{
        "key": str(HEAD.number),
        "base": base,
        "commit": {"sha": sha},
        "analysisDate": date,
        "status": {"qualityGateStatus": quality, "bugs": 0, "vulnerabilities": 0, "codeSmells": smells},
    }]}


class SonarGateTest(unittest.TestCase):
    def test_zero_findings_on_exact_head(self):
        fetch = Mock(side_effect=[analysis(), {"total": 0}, analysis()])
        self.assertEqual(evaluate(fetch, HEAD).counts, (0, 0, 0))
        self.assertEqual(fetch.call_count, 3)
        self.assertEqual(fetch.call_args_list[1].args[1]["pullRequest"], "29")
        self.assertEqual(fetch.call_args_list[1].args[1]["resolved"], "false")

    def test_stale_or_missing_analysis(self):
        for payload in (analysis(sha="b" * 40), analysis(base="different"), {"pullRequests": []}, {}):
            with self.subTest(payload=payload):
                fetch = Mock(return_value=payload)
                with self.assertRaises(AnalysisPending):
                    evaluate(fetch, HEAD)

    def test_retry_stale_then_fresh(self):
        fetch = Mock(side_effect=[analysis(sha="b" * 40), analysis(), {"total": 0}, analysis()])
        sleep = Mock()
        wait_for_analysis(fetch, HEAD, attempts=2, sleep=sleep)
        sleep.assert_called_once()

    def test_failed_quality_gate(self):
        fetch = Mock(return_value=analysis(quality="ERROR"))
        with self.assertRaises(AnalysisRejected):
            evaluate(fetch, HEAD)

    def test_open_optional_issues_fail_even_if_quality_gate_ok(self):
        for status, issue_total in ((analysis(smells=10), 10), (analysis(), 1), (analysis(smells=1), 0)):
            with self.subTest(issue_total=issue_total):
                fetch = Mock(side_effect=[status, {"total": issue_total}, status])
                with self.assertRaises(AnalysisRejected):
                    evaluate(fetch, HEAD)

    def test_new_analysis_during_issue_lookup_is_not_accepted(self):
        for after in (analysis(sha="b" * 40), analysis(date="new date")):
            with self.subTest(after=after):
                fetch = Mock(side_effect=[analysis(), {"total": 0}, after])
                with self.assertRaises(AnalysisPending):
                    evaluate(fetch, HEAD)

    def test_unavailable_api_exhausts_bounded_attempts(self):
        fetch = Mock(side_effect=AnalysisPending("API unavailable"))
        sleep = Mock()
        with self.assertRaises(AnalysisPending):
            wait_for_analysis(fetch, HEAD, attempts=3, sleep=sleep)
        self.assertEqual(fetch.call_count, 3)
        self.assertEqual(sleep.call_count, 2)

    def test_network_access_error_is_pending(self):
        with patch("sonar_pr_gate.urlopen", side_effect=URLError("offline")):
            with self.assertRaises(AnalysisPending):
                fetch_json("api/issues/search", {"pullRequest": "29"})

    def test_missing_or_invalid_issue_totals_fail_closed(self):
        for response in ({}, {"total": None}, {"total": False}, {"total": -1}):
            with self.subTest(response=response):
                fetch = Mock(side_effect=[analysis(), response])
                with self.assertRaises(AnalysisPending):
                    evaluate(fetch, HEAD)

    def test_validate_event_metadata(self):
        event = {
            "number": 29,
            "repository": {"full_name": "ayanozturk/tusk"},
            "pull_request": {"head": {"sha": HEAD.sha}, "base": {"ref": "main"}},
        }
        self.assertEqual(pull_request_head(event), HEAD)
        event["pull_request"]["head"]["sha"] = 'bad input'
        with self.assertRaises(AnalysisRejected):
            pull_request_head(event)


if __name__ == "__main__":
    unittest.main()
