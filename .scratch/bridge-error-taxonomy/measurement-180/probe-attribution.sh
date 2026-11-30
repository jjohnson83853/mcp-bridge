#!/usr/bin/env bash
# Attribution probe for the deployed mcp-bridge.
# Run on the docker host from the compose directory (host 127.0.0.1:6080 -> container port 8080).
# Read-only: initialize, then failing tools/call requests. No state mutation.
set -u
URL=${URL:-http://127.0.0.1:6080/mcp}
TOKEN=${TOKEN:-}
if [ -z "$TOKEN" ] && [ -f .env ]; then
  TOKEN=$(grep -m1 '^BRIDGE_CLIENT_TOKEN=' .env | cut -d= -f2-)
fi
if [ -z "$TOKEN" ]; then
  TOKEN=$(docker inspect mcp-bridge --format '{{range .Config.Env}}{{println .}}{{end}}' 2>/dev/null | sed -n 's/^BRIDGE_CLIENT_TOKEN=//p' | head -1)
fi
if [ -z "${TOKEN:-}" ]; then
  echo "no TOKEN: pass TOKEN=..., or run from the compose dir (./.env), or make container 'mcp-bridge' inspectable"
  exit 2
fi

HEAD=(-H "Authorization: Bearer $TOKEN" -H 'Content-Type: application/json' -H 'Accept: application/json, text/event-stream')
SID=""
post() {
  local body=$1 extra=()
  [ -n "$SID" ] && extra=(-H "Mcp-Session-Id: $SID")
  curl -sS -D /tmp/probe.hdr -o /tmp/probe.body -w '%{http_code}' "${HEAD[@]}" "${extra[@]}" --data "$body" "$URL"
}
lastdata() { sed -n 's/^data: //p' /tmp/probe.body | tail -1; }
show() { lastdata | jq -c "$1" 2>/dev/null || { echo 'RAW:'; lastdata | head -c 400; echo; }; }

echo '== build actually serving =='
docker inspect mcp-bridge --format 'image_id={{.Image}}{{"\n"}}created={{.Created}}{{"\n"}}repo={{.Config.Image}}' 2>/dev/null || echo 'container mcp-bridge not found on this host'

echo; echo '== initialize =='
code=$(post '{"jsonrpc":"2.0","id":1,"method":"initialize","params":{"protocolVersion":"2025-06-18","capabilities":{},"clientInfo":{"name":"attribution-probe","version":"1"}}}')
SID=$(grep -i '^mcp-session-id:' /tmp/probe.hdr | tr -d '\r' | awk '{print $2}' | tail -1)
echo "http=$code session=${SID:-none}"
show '.result.serverInfo'

post '{"jsonrpc":"2.0","method":"notifications/initialized"}' >/dev/null

call() {
  local id=$1 name=$2 args=$3 code
  code=$(post "{\"jsonrpc\":\"2.0\",\"id\":$id,\"method\":\"tools/call\",\"params\":{\"name\":\"$name\",\"arguments\":$args}}")
  echo; echo "== $name $args  http=$code"
  show '.result | {isError, text: .content[0].text, structured: .structuredContent}'
}

# 1. argument failure on a real indexed tool: does structuredContent name the subject?
call 2 call_tool '{"tool_name":"github__issue_read","arguments":{"repo":123}}'
# 2. existing tool described (wrong-server-prefix case): what does the miss say?
call 3 describe_tool '{"tool_name":"github__wiki_read_note"}'
# 3. nonexistent tool: must be distinguishable from #2
call 4 describe_tool '{"tool_name":"nope_not_a_tool"}'
rm -f /tmp/probe.hdr /tmp/probe.body
