"""Fail closed until Sonar has analysed this exact PR head without findings."""
from dataclasses import dataclass
import json
import os
import re
import sys
import time
from urllib.parse import urlencode, urlsplit
from urllib.request import Request, urlopen

PROJECT = "ayanozturk_tusk"
REPOSITORY = "ayanozturk/tusk"
SONAR_URL = "https://sonarcloud.io"
ATTEMPTS = 12
RETRY_SECONDS = 15


class AnalysisPending(RuntimeError):
    """Analysis is missing, stale, malformed or temporarily unavailable."""


class AnalysisRejected(RuntimeError):
    """An analysis of the exact requested PR head did not pass."""


@dataclass(frozen=True)
class PullRequestHead:
    number: int
    sha: str
    base: str


@dataclass(frozen=True)
class Analysis:
    date: str
    quality_gate: str
    counts: tuple


def pull_request_head(event):
    """Use event metadata, not branch names supplied to a shell."""
    try:
        number = event["number"]
        pr = event["pull_request"]
        sha = pr["head"]["sha"]
        base = pr["base"]["ref"]
        repo = event["repository"]["full_name"]
    except (KeyError, TypeError) as exc:
        raise AnalysisRejected("Invalid pull-request event metadata.") from exc
    if isinstance(number, bool) or not isinstance(number, int) or number <= 0 or repo != REPOSITORY:
        raise AnalysisRejected("Unexpected pull-request number or repository.")
    if not isinstance(sha, str) or not re.fullmatch(r"[0-9a-f]{40}", sha):
        raise AnalysisRejected("Invalid pull-request head SHA.")
    if not isinstance(base, str) or not base:
        raise AnalysisRejected("Invalid pull-request base.")
    return PullRequestHead(number, sha, base)


def fetch_json(path, params):
    url = f"{SONAR_URL}/{path}?{urlencode(params)}"
    request = Request(url, headers={"Accept": "application/json", "User-Agent": "Tusk-Sonar-PR-Gate"})
    try:
        with urlopen(request, timeout=10) as response:
            final = urlsplit(response.geturl())
            if final.scheme != "https" or final.netloc != "sonarcloud.io":
                raise AnalysisPending("Unexpected Sonar response origin.")
            data = json.load(response)
    except (OSError, ValueError) as exc:
        raise AnalysisPending(f"Sonar API unavailable ({type(exc).__name__}).") from exc
    if not isinstance(data, dict):
        raise AnalysisPending("Invalid Sonar response.")
    return data


def checked_count(value):
    if isinstance(value, bool) or not isinstance(value, int) or value < 0:
        raise AnalysisPending("Sonar finding count missing or invalid.")
    return value


def matching_analysis(fetch, head):
    payload = fetch("api/project_pull_requests/list", {"project": PROJECT})
    rows = payload.get("pullRequests")
    if not isinstance(rows, list) or not all(isinstance(row, dict) for row in rows):
        raise AnalysisPending("Sonar pull-request list unavailable.")
    matches = [row for row in rows if str(row.get("key")) == str(head.number)]
    if len(matches) != 1:
        raise AnalysisPending("No unique Sonar analysis for this PR.")
    return exact_analysis(matches[0], head)


def exact_analysis(row, head):
    commit = row.get("commit")
    if not isinstance(commit, dict) or commit.get("sha") != head.sha or row.get("base") != head.base:
        raise AnalysisPending("Sonar analysis has a different PR head or base.")
    date, status = row.get("analysisDate"), row.get("status")
    if not isinstance(date, str) or not date or not isinstance(status, dict):
        raise AnalysisPending("Sonar analysis metadata is incomplete.")
    quality = status.get("qualityGateStatus")
    if quality == "ERROR":
        raise AnalysisRejected("Sonar quality gate failed for this exact head.")
    if quality != "OK":
        raise AnalysisPending("Sonar quality gate is not yet available.")
    counts = tuple(checked_count(status.get(name)) for name in ("bugs", "vulnerabilities", "codeSmells"))
    return Analysis(date, quality, counts)


def evaluate(fetch, head):
    before = matching_analysis(fetch, head)
    result = fetch("api/issues/search", {
        "componentKeys": PROJECT,
        "pullRequest": str(head.number),
        "resolved": "false",
        "ps": "1",
    })
    unresolved = checked_count(result.get("total"))
    after = matching_analysis(fetch, head)
    if before != after:
        raise AnalysisPending("Sonar analysis changed during issue lookup.")
    if unresolved or any(after.counts):
        raise AnalysisRejected(
            f"Sonar reports {unresolved} unresolved PR issues; "
            f"bug/vulnerability/code-smell counts {after.counts}."
        )
    return after


def wait_for_analysis(fetch, head, attempts=ATTEMPTS, sleep=time.sleep):
    for attempt in range(1, attempts + 1):
        try:
            return evaluate(fetch, head)
        except AnalysisPending as exc:
            if attempt == attempts:
                raise
            print(f"Sonar attempt {attempt}/{attempts}: {exc}", file=sys.stderr)
            sleep(RETRY_SECONDS)
    raise AnalysisPending("No Sonar analysis attempt completed.")


def main():
    try:
        with open(os.environ["GITHUB_EVENT_PATH"], encoding="utf-8") as stream:
            head = pull_request_head(json.load(stream))
        wait_for_analysis(fetch_json, head)
    except (AnalysisPending, AnalysisRejected, KeyError, OSError, ValueError) as exc:
        print(f"Sonar PR issue gate failed: {exc}", file=sys.stderr)
        return 1
    print(f"Sonar PR {head.number} head {head.sha}: quality gate OK, zero unresolved PR findings.")
    return 0


if __name__ == "__main__":
    sys.exit(main())
