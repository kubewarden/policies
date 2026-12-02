#!/usr/bin/env bash
# Saves what the agent needs to know about the failure of the current workflow run: the full log of
# every failed job, the make targets that failed, and the changes of the pull request.
#
# Environment:
#   GH_TOKEN, GITHUB_REPOSITORY, GITHUB_RUN_ID  as in GitHub Actions
#   AI_FIX_SCOPE   "policies" for the CI workflow, "crates" for the CI crates workflow
#   OUT_DIR        directory to write to
#   PR_NUMBER, HEAD_REF, HEAD_SHA, BASE_REF  describe the pull request

set -euo pipefail

: "${GITHUB_REPOSITORY:?}" "${GITHUB_RUN_ID:?}" "${AI_FIX_SCOPE:?}" "${OUT_DIR:?}"

mkdir -p "$OUT_DIR/logs"
: >"$OUT_DIR/targets.txt"

# Prints "<directory> <make target>" for the job, or nothing when no make target runs the same check.
target_for_job() {
	local name=$1 target
	case "$AI_FIX_SCOPE" in
	policies)
		if [[ $name =~ ^Policy\ \((policies/[A-Za-z0-9._-]+)\)\ /\ (linter|build|unit-test|e2e-test)$ ]]; then
			case ${BASH_REMATCH[2]} in
			linter) target=lint ;;
			build) target=policy.wasm ;;
			unit-test) target='test' ;;
			e2e-test) target=e2e-tests ;;
			esac
			echo "${BASH_REMATCH[1]} $target"
		fi
		;;
	crates)
		if [[ $name =~ ^(Check|Unit\ tests|Rustfmt|Clippy)\ \(([A-Za-z0-9._-]+)\)$ ]]; then
			case ${BASH_REMATCH[1]} in
			Check) target=check ;;
			"Unit tests") target='test' ;;
			Rustfmt) target=fmt ;;
			Clippy) target=lint ;;
			esac
			echo "policies/crates/${BASH_REMATCH[2]} $target"
		fi
		;;
	esac
}

gh api --paginate "repos/$GITHUB_REPOSITORY/actions/runs/$GITHUB_RUN_ID/jobs?per_page=100" --jq '.jobs[]' |
	jq -s '[.[] | select(.conclusion == "failure" and (.name | startswith("AI fix") | not))
	        | {id, name, url: .html_url, failed_steps: [.steps[]? | select(.conclusion == "failure") | .name]}]' \
		>"$OUT_DIR/failed-jobs.json"

while IFS=$'\t' read -r id name; do
	if pair=$(target_for_job "$name") && [ -n "$pair" ]; then
		echo "$pair" >>"$OUT_DIR/targets.txt"
	fi

	# The full log. Only the colors and the timestamps are removed, so that grep works well.
	file="$OUT_DIR/logs/$(printf '%s' "$name" | tr -c 'A-Za-z0-9._-' '_').log"
	if gh api --allow-escape-sequences "repos/$GITHUB_REPOSITORY/actions/jobs/$id/logs" >"$file.raw"; then
		sed -E 's/\x1b\[[0-9;]*[A-Za-z]//g; s/^[0-9]{4}-[0-9]{2}-[0-9]{2}T[0-9:.]+Z //' "$file.raw" >"$file"
	else
		echo "[the log of this job is not available]" >"$file"
	fi
	rm -f "$file.raw"
done < <(jq -r '.[] | [.id, .name] | @tsv' "$OUT_DIR/failed-jobs.json")

sort -u -o "$OUT_DIR/targets.txt" "$OUT_DIR/targets.txt"

# What Renovate changed. The head -c can close the pipe early, so ignore the exit status.
if [ -n "${PR_NUMBER:-}" ]; then
	{ gh pr diff "$PR_NUMBER" --repo "$GITHUB_REPOSITORY" | head -c 200000 >"$OUT_DIR/pr.diff"; } 2>/dev/null || true
fi
touch "$OUT_DIR/pr.diff"

{
	echo "# Failure context"
	echo
	echo "- Pull request: #${PR_NUMBER:-unknown}"
	echo "- Branch: ${HEAD_REF:-unknown} (commit ${HEAD_SHA:-unknown})"
	echo "- Base branch: ${BASE_REF:-unknown}"
	echo "- Workflow run: https://github.com/$GITHUB_REPOSITORY/actions/runs/$GITHUB_RUN_ID"
} >"$OUT_DIR/context.md"

echo "failed jobs: $(jq length "$OUT_DIR/failed-jobs.json"), targets to verify: $(wc -l <"$OUT_DIR/targets.txt")"
