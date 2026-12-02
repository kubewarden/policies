#!/usr/bin/env bash
# Runs inside the nono sandbox. Starts the agent, runs the failing targets again, and writes the
# patch only when they pass. Everything that this script writes goes to AI_FIX_OUT.
#
# Environment:
#   AI_FIX_LOGS    directory with the files that collect-logs.sh wrote (read-only)
#   AI_FIX_OUT     directory for the results
#   AI_FIX_PROMPT  file with the instructions of the agent
#   AI_FIX_MODEL   id of the model, in the "llm" provider of pi
#   AI_FIX_PI_DIR  configuration directory of pi, with the models.json that defines the "llm" provider
# The working directory is the checkout of the failing commit.
#
# Results in AI_FIX_OUT:
#   fix.patch      the change of the agent. Only when the targets pass again.
#   summary.md     the text of the agent for the pull request
#   status         "fixed", "no-change", "not-verified", "targets-fail" or "error"
#   agent.log, verify.log, sessions/   for debugging

set -uo pipefail

: "${AI_FIX_LOGS:?}" "${AI_FIX_OUT:?}" "${AI_FIX_PROMPT:?}" "${AI_FIX_MODEL:?}" "${AI_FIX_PI_DIR:?}"

agent_timeout=${AI_FIX_AGENT_TIMEOUT:-35m}
target_timeout=${AI_FIX_TARGET_TIMEOUT:-15m}

mkdir -p "$AI_FIX_OUT/sessions"

# Stops with an error. Without this, a broken git gives an empty patch, and the result looks like
# "the agent changed nothing".
fail() {
	echo "error" >"$AI_FIX_OUT/status"
	echo "run-agent.sh: $*" >&2
	exit 1
}

base=$(git rev-parse HEAD) || fail "git cannot read the checkout"

# Git runs with these options, so that the configuration of the checkout cannot run a program.
git_safe() {
	git -c core.fsmonitor=false -c core.hooksPath=/dev/null -c diff.external= -c core.pager=cat "$@"
}

# pi does not load extensions, skills, MCP servers or project settings from the checkout.
timeout --signal=TERM --kill-after=60 "$agent_timeout" \
	pi --print \
	--agent-dir "$AI_FIX_PI_DIR" \
	--no-approve --no-extensions --no-mcp --no-skills --no-prompt-templates --no-themes \
	--offline \
	--session-dir "$AI_FIX_OUT/sessions" \
	--provider llm --model "$AI_FIX_MODEL" \
	--tools read,bash,edit,write,grep,find,ls \
	"@$AI_FIX_PROMPT" \
	"The failure is described in $AI_FIX_LOGS. Write your summary to $AI_FIX_OUT/summary.md." \
	>"$AI_FIX_OUT/agent.log" 2>&1
echo "agent exit status: $?" >>"$AI_FIX_OUT/agent.log"

# The .git directory is read-only in the sandbox, so git writes its index and its new objects to
# AI_FIX_OUT instead.
export GIT_INDEX_FILE="$AI_FIX_OUT/git-index"
export GIT_OBJECT_DIRECTORY="$AI_FIX_OUT/git-objects"
export GIT_ALTERNATE_OBJECT_DIRECTORIES="$PWD/.git/objects"
mkdir -p "$GIT_OBJECT_DIRECTORY"
cp .git/index "$GIT_INDEX_FILE" || fail "cannot copy the git index"

git_safe add -A || fail "git add failed"
git_safe diff --cached --no-ext-diff --no-textconv --no-color "$base" >"$AI_FIX_OUT/candidate.patch" ||
	fail "git diff failed"

if [ ! -s "$AI_FIX_OUT/candidate.patch" ]; then
	echo "no-change" >"$AI_FIX_OUT/status"
	exit 0
fi

# Run the failing targets again, on the changed tree. The patch is what the agent wrote. It does
# not include the files that the targets write.
targets_ok=true
count=0
: >"$AI_FIX_OUT/verify.log"
while read -r dir target; do
	[ -n "$dir" ] || continue
	count=$((count + 1))
	if ! [[ $dir =~ ^policies/[A-Za-z0-9._-]+(/[A-Za-z0-9._-]+)*$ ]] || ! [[ $target =~ ^[a-z0-9.-]+$ ]] || [ ! -d "$dir" ]; then
		echo "== skip: invalid target '$dir' '$target'" >>"$AI_FIX_OUT/verify.log"
		targets_ok=false
		continue
	fi
	echo "== make -C $dir $target" >>"$AI_FIX_OUT/verify.log"
	if timeout --signal=TERM --kill-after=60 "$target_timeout" make -C "$dir" "$target" >>"$AI_FIX_OUT/verify.log" 2>&1; then
		echo "== PASS: $dir $target" >>"$AI_FIX_OUT/verify.log"
	else
		echo "== FAIL: $dir $target" >>"$AI_FIX_OUT/verify.log"
		targets_ok=false
	fi
done <"$AI_FIX_LOGS/targets.txt"

if [ "$count" -eq 0 ]; then
	echo "not-verified" >"$AI_FIX_OUT/status"
elif [ "$targets_ok" = true ]; then
	cp "$AI_FIX_OUT/candidate.patch" "$AI_FIX_OUT/fix.patch"
	echo "fixed" >"$AI_FIX_OUT/status"
else
	echo "targets-fail" >"$AI_FIX_OUT/status"
fi
exit 0
