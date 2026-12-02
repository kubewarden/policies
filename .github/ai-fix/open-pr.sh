#!/usr/bin/env bash
# Applies the patch of the agent to the branch of the failing pull request, and opens a draft pull
# request that targets that branch. The pull request is never merged here: a person reviews it.
#
# This script runs with a token that can write to the repository, so it never runs the code of the
# repository. It only runs git and gh on a checkout.
#
# Environment:
#   GH_TOKEN              token of the GitHub App. The checkout also uses it to push.
#   GITHUB_REPOSITORY     as in GitHub Actions
#   PR_NUMBER             number of the failing pull request
#   BASE_BRANCH           branch of the failing pull request. The new pull request targets it.
#   HEAD_SHA              commit of BASE_BRANCH that CI ran on. The checkout is at this commit.
#   SCOPE                 "policies" or "crates"
#   RESULT_DIR            directory with fix.patch and summary.md from the agent job
#   AI_FIX_MODEL          model of the agent, for the commit message
#   PR_LABEL              label of the new pull request, default "kind/automation"

set -euo pipefail

: "${GH_TOKEN:?}" "${GITHUB_REPOSITORY:?}" "${PR_NUMBER:?}" "${BASE_BRANCH:?}" "${HEAD_SHA:?}" "${SCOPE:?}" "${RESULT_DIR:?}"
: "${AI_FIX_MODEL:?}"

label=${PR_LABEL:-kind/automation}

# These values come from the pull request, so check them before they go in a command
[[ $PR_NUMBER =~ ^[0-9]+$ ]] || {
	echo "invalid pull request number" >&2
	exit 1
}
[[ $BASE_BRANCH =~ ^[A-Za-z0-9._/-]+$ ]] || {
	echo "invalid branch name" >&2
	exit 1
}
[[ $SCOPE =~ ^(policies|crates)$ ]] || {
	echo "invalid scope" >&2
	exit 1
}

patch=$RESULT_DIR/fix.patch

# CI ran on HEAD_SHA. When Renovate pushed since then, the patch is stale, and the new CI run
# starts a new attempt.
git fetch --quiet origin "$BASE_BRANCH"
if [ "$(git rev-parse FETCH_HEAD)" != "$HEAD_SHA" ]; then
	echo "::notice::The branch $BASE_BRANCH moved since CI ran. A new run will make a new attempt."
	exit 0
fi
[ "$(git rev-parse HEAD)" = "$HEAD_SHA" ] || {
	echo "the checkout is not at $HEAD_SHA" >&2
	exit 1
}

fix_branch=ai-fix/$SCOPE/$BASE_BRANCH

git apply --index "$patch"

# shellcheck disable=SC2016
passed=$(grep -a '^== PASS: ' "$RESULT_DIR/verify.log" 2>/dev/null | sed 's/^== PASS: /- `/; s/$/`/' | head -n 20 || true)

title="chore(deps): proposed fix for the CI failure of #$PR_NUMBER"
# The DCO check of the repository needs a Signed-off-by line, so the commit uses -s.
git -c user.name="Kubewarden bot" -c user.email="cncf-kubewarden-maintainers@lists.cncf.io" \
	commit --quiet -s -F - <<EOF
$title

An AI agent wrote this change in a sandbox. A person must review it.

Assisted-by: $AI_FIX_MODEL
EOF

git push --quiet --force origin "HEAD:refs/heads/$fix_branch"

body=$(mktemp)
{
	echo "> [!WARNING]"
	echo "> An AI agent wrote this draft pull request. Read the change with care before you merge it."
	echo
	echo "CI failed on #$PR_NUMBER. This pull request targets its branch (\`$BASE_BRANCH\`), not \`main\`."
	echo "Merge it into that branch if the change is right, or close it."
	echo
	echo "The agent ran these checks again in its sandbox, and they passed. CI runs on this pull request too."
	echo
	echo "${passed:-- none}"
	echo
	echo "## Summary of the agent"
	echo
	if [ -s "$RESULT_DIR/summary.md" ]; then
		# The text comes from the agent. Cut it, and do not let it notify people.
		head -c 6000 "$RESULT_DIR/summary.md" | sed 's/@/@\xe2\x80\x8b/g'
	else
		echo "The agent did not write a summary."
	fi
} >"$body"

existing=$(gh pr list --repo "$GITHUB_REPOSITORY" --head "$fix_branch" --base "$BASE_BRANCH" --state open \
	--json number --jq '.[0].number // empty')
if [ -n "$existing" ]; then
	gh pr edit "$existing" --repo "$GITHUB_REPOSITORY" --title "$title" --body-file "$body"
	echo "updated #$existing"
else
	gh pr create --repo "$GITHUB_REPOSITORY" --draft --base "$BASE_BRANCH" --head "$fix_branch" \
		--title "$title" --body-file "$body" --label "$label"
fi
