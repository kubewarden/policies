# Turns the events of pi into one short line for each action of the agent.
#
# Usage: pi --mode json ... | jq -R -r --unbuffered -f progress.jq
#
# pi in the JSON mode writes one JSON object on each line. A line that is not JSON is dropped. The
# tool results are not printed, because a result can contain the content of any file.
#
# Every line that this filter prints starts with "[agent]". The text comes from the agent, so a
# line must never start with "::": the runner reads such a line as a workflow command.

def clean: gsub("[[:cntrl:]]"; " ");

def clip($n): if length > $n then .[:$n] + "..." else . end;

# The content of a message is a string or a list of blocks. Keep the text blocks.
def text:
  if type == "array" then [.[] | select(.type == "text") | .text] | join(" ")
  else tostring
  end;

fromjson? // empty
| if .type == "tool_execution_start" then
    "[agent] " + .toolName + ": "
    + ((.args.command // .args.path // .args.pattern // (.args | tostring)) | tostring | clean | clip(200))
  elif .type == "tool_execution_end" then
    "[agent]   " + (if .isError then "failed" else "ok" end)
    + (if .durationMs then " (" + ((.durationMs / 100 | floor) / 10 | tostring) + "s)" else "" end)
  elif .type == "message_end" and .message.role == "assistant" then
    (.message.content | text | clean | clip(400)) as $text
    | if ($text | length) > 0 then "[agent] says: " + $text else empty end
  elif .type == "auto_retry_start" then
    "[agent] retry " + (.attempt | tostring) + " of " + (.maxAttempts | tostring)
    + ": " + (.errorMessage | tostring | clean | clip(120))
  else empty
  end
