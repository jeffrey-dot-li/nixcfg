-- rex -S SERVER do open-beside.lua url='nvim-beside:///path?block=block:…#L12'
--
-- Opens a file link from Pi in the Neovim beside that Pi, on the machine it runs
-- on: `beside open` runs there, in a terminal without a window. Fails if the
-- pane is not on this server.
local url = rex.args.url or ""
local block = url:match("[?&]block=(block:[%w-]+)")
if not block then error("the link names no pane", 0) end

local session
for _, s in ipairs((rex.call("session.list") or {}).sessions or {}) do
  local attached = rex.call("session.attach", { session_id = s.session_id })
  for _, w in ipairs(attached and attached.view.windows or {}) do
    for _, layer in ipairs(w.layers or {}) do
      for _, b in ipairs(layer.blocks or {}) do
        if b.block_id == block then session = s.session_id end
      end
    end
  end
end
if not session then error("no such pane", 0) end

local made, err = rex.call("session.new_block", {
  session_id = session,
  flavor = "com.superlogical.terminal.shell",
  label = "open link",
  options = {
    shell = "none",
    command = {
      "sh", "-c",
      [[export REX_BLOCK=$1
for dir in "$HOME/.nix-profile/bin" "/etc/profiles/per-user/$(id -un)/bin" /run/current-system/sw/bin; do
  if [ -x "$dir/beside" ]; then export PATH="$dir:$PATH"; found=1; break; fi
done
if [ -n "$found" ]; then out=$(beside open "$2" 2>&1); else out="nixcfg is not installed there"; false; fi
echo "BESIDE-EXIT $? $out"; sleep 60]],
      "sh", block, url,
    },
    size = { columns = 400, rows = 10 },
  },
})
if not made then error(err, 0) end
local result
for _ = 1, 200 do
  local screen = rex.call("block.method", { session_id = session, block_id = made.block_id, method = "format", args = { trim = true, unwrap = true } })
  local code, out = (screen and screen.content or ""):match("BESIDE%-EXIT (%d+) ?(.*)")
  if code then
    result = code == "0" and "" or (out ~= "" and out or "it failed")
    break
  end
  rex.sleep(0.05)
end
rex.call("block.close", { session_id = session, block_id = made.block_id })
if result ~= "" then error(result or "no answer", 0) end
