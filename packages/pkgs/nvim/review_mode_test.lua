-- Tests for review_mode.lua, without plugins and with stub `gh` and `rex`:
--   nvim -u NONE -i NONE --headless -l packages/pkgs/nvim/review_mode_test.lua

local here = vim.fs.dirname(vim.fs.abspath(debug.getinfo(1, "S").source:sub(2)))
local tmp = vim.uv.fs_realpath(vim.fn.tempname():match("^(.*)/")) .. "/review-test"
vim.fn.mkdir(tmp .. "/bin", "p")
vim.env.PATH = tmp .. "/bin:" .. vim.env.PATH
vim.env.GIT_CONFIG_GLOBAL = tmp .. "/gitconfig"

local function write(path, lines) vim.fn.mkdir(vim.fs.dirname(path), "p") vim.fn.writefile(lines, path) end
local function read(path) return table.concat(vim.fn.readfile(path), "\n") end
local function sh(...)
  local res = vim.system({ ... }, { text = true }):wait()
  assert(res.code == 0, table.concat({ ... }, " ") .. ": " .. res.stderr)
  return vim.trim(res.stdout)
end
local function eq(want, got)
  if not vim.deep_equal(want, got) then
    error("\nwant: " .. vim.inspect(want) .. "\n got: " .. vim.inspect(got), 2)
  end
end

write(tmp .. "/gitconfig", { "[user]", "name=t", "email=t@t", "[init]", "defaultbranch=main" })
for _, name in ipairs({ "gh", "rex" }) do
  local script = ('#!/bin/sh\nprintf "%%s\\n" "$@" > %s/%s.argv\n[ "$1" = api ] && cat > %s/%s.stdin\n[ ! -e %s/fail ] || { echo broken >&2; exit 1; }\n')
    :format(tmp, name, tmp, name, tmp)
  write(tmp .. "/bin/" .. name, vim.split(script, "\n"))
  vim.uv.fs_chmod(tmp .. "/bin/" .. name, 493)
end

local messages = {}
vim.notify = function(msg) table.insert(messages, msg) end
local answers = {} -- consumed by the prompts, in order
local function answer(...) answers = { ... } end
vim.ui.select = function(items, _, cb)
  local a = table.remove(answers, 1)
  for i, item in ipairs(items) do
    if item == a or i == a then return cb(item, i) end
  end
  if a ~= nil then error("no such choice: " .. tostring(a)) end
  cb(nil)
end
vim.ui.input = function(_, cb) cb(table.remove(answers, 1)) end

local clipboard
vim.g.clipboard = {
  name = "stub",
  copy = { ["+"] = function(lines) clipboard = table.concat(lines, "\n") end, ["*"] = function() end },
  paste = { ["+"] = function() return {} end, ["*"] = function() return {} end },
}

vim.g.mapleader = " "
vim.o.hidden = true
dofile(here .. "/review_mode.lua")
local function press(keys) vim.api.nvim_feedkeys(vim.keycode(keys), "mx", false) end

-- A repo in the state `review` leaves behind: HEAD = base, tree = head.
local count = 0
local repo, head
local function new_repo(state)
  vim.cmd("silent! %bwipeout!")
  count = count + 1
  repo = tmp .. "/repo" .. count
  local lines = {}
  for i = 1, 40 do lines[i] = "line " .. i end
  write(repo .. "/a.txt", lines)
  write(repo .. "/old.txt", vim.list_slice(lines, 1, 30))
  write(repo .. "/same.txt", { "x", "y" })
  vim.cmd.cd(repo)
  sh("git", "init", "-q")
  sh("git", "add", "-A")
  sh("git", "commit", "-qm", "base")
  local base = sh("git", "rev-parse", "HEAD")
  sh("git", "switch", "-qc", "feat")
  lines[10] = "line ten"
  write(repo .. "/a.txt", lines)
  sh("git", "mv", "old.txt", "new name.txt")
  write(repo .. "/new name.txt", vim.list_extend({ "added" }, vim.list_slice(lines, 1, 30)))
  write(repo .. "/z.txt", { "++ b/fake", "two", "three" })
  sh("git", "add", "-A")
  sh("git", "commit", "-qm", "feat")
  head = sh("git", "rev-parse", "HEAD")
  sh("git", "switch", "-q", "--detach")
  sh("git", "reset", "-q", "-N", base)
  if state then
    write(repo .. "/.git/review-state.json", { vim.json.encode(vim.tbl_extend("force", {
      kind = "agent", target = "feat", title = "50% off", base_ref = "main", base_sha = base, head_sha = head,
      round = 1, comments = {},
    }, state)) })
  end
end
local function state() return vim.json.decode(read(repo .. "/.git/review-state.json")) end
local function comment(file, keys, ctype, text)
  vim.cmd.edit(vim.fn.fnameescape(file))
  answer(ctype and ctype .. ": " .. text or text)
  press(keys .. " Rc")
end
local function where() -- file:start-end of every comment
  return vim.tbl_map(function(c) return ("%s:%d-%d"):format(c.file, c.start_line, c.end_line) end, state().comments)
end

local tests = {}

function tests.comments_on_a_line_and_a_range()
  new_repo({})
  comment("a.txt", "10G", "issue", " fix it ")
  comment("a.txt", "20GVkk", "nit", "upwards")
  eq({ "a.txt:10-10", "a.txt:18-20" }, where())
  eq("fix it", state().comments[1].text)
  eq("n", vim.fn.mode())
  answer(nil) -- cancelled
  press(" Rc")
  eq(2, #state().comments)
end

function tests.comments_follow_edits()
  new_repo({})
  comment("a.txt", "10G", "issue", "x")
  comment("a.txt", "20GVjj", "nit", "y")
  press("ggOnew<Esc>")
  vim.cmd("silent write")
  eq({ "a.txt:11-11", "a.txt:21-23" }, where())
  press("22Gonew<Esc>") -- inside the range, not saved
  vim.cmd.edit("same.txt")
  eq({ "a.txt:11-11", "a.txt:21-24" }, where())
  vim.cmd.edit("a.txt")
  vim.cmd("edit!") -- discards the unsaved line
  vim.wait(50)
  vim.cmd("bwipeout")
  vim.cmd.edit("a.txt")
  local m = vim.api.nvim_buf_get_extmarks(0, vim.api.nvim_get_namespaces().nixcfg_review_mode, 0, -1, {})
  eq(10, m[1][2])
end

function tests.follows_new_commits()
  new_repo({ kind = "agent", target = "work", base_sha = "x" })
  local work = repo .. "-agent"
  sh("git", "-C", repo, "branch", "work", head)
  sh("git", "-C", repo, "worktree", "add", "-q", work, "work")
  comment("a.txt", "20G", "nit", "stays on its line")
  press("25G")
  local here_line = vim.api.nvim_get_current_line()
  ReviewMode.check_for_update()
  -- A stub of `review update`: Go's tests cover the real one.
  local text = vim.fn.readfile(work .. "/a.txt")
  table.insert(text, 3, "added by the agent")
  vim.fn.writefile(text, work .. "/a.txt")
  sh("git", "-C", work, "commit", "-qam", "fix")
  local new = vim.trim(vim.fn.system({ "git", "-C", work, "rev-parse", "HEAD" }))
  local st = state()
  st.seen_head_sha, st.head_sha, st.comments[1].start_line, st.comments[1].end_line = head, new, 21, 21
  write(tmp .. "/next.json", { vim.json.encode(st) })
  write(tmp .. "/bin/review", { "#!/bin/sh", ("cp %s/a.txt %s/a.txt; cp %s/next.json %s/.git/review-state.json"):format(work, repo, tmp, repo) })
  vim.uv.fs_chmod(tmp .. "/bin/review", 493)

  ReviewMode.check_for_update()
  vim.wait(3000, function() return state().head_sha == new and vim.fn.line(".") == 26 end)
  eq({ 26, here_line }, { vim.fn.line("."), vim.api.nvim_get_current_line() })
  eq({ "a.txt:21-21" }, where())
  press(" nu")
  eq({ 3, "added by the agent" }, { vim.fn.line("."), vim.api.nvim_get_current_line() })
  press(" Ru")
  eq(nil, state().seen_head_sha)
  eq({ "a.txt:21-21" }, where())

  -- Unsaved changes in a file that was updated hold the update back.
  table.insert(text, 1, "again")
  vim.fn.writefile(text, work .. "/a.txt")
  sh("git", "-C", work, "commit", "-qam", "again")
  press("Gomine<Esc>")
  ReviewMode.check_for_update()
  vim.wait(500)
  eq(new, state().head_sha)
  eq("mine", vim.fn.getline("$"))
  vim.cmd("edit!")
end

function tests.lines_are_sent_as_of_the_reviewed_commit()
  new_repo({ agent_block = "b1" })
  comment("a.txt", "10G", "issue", "first")
  comment("a.txt", "20GVj", "nit", "range")
  comment("same.txt", "2G", "question", "why?")
  comment("same.txt", "1G", nil, "see: this has no type")
  vim.cmd.edit("a.txt")
  press("ggOnew<Esc>15Gdd")
  press(" Rs")
  local want = ("Review feedback (round 1 on feat; line numbers as of %s):\n1. [issue] `a.txt:10`: first\n"
    .. "2. [nit] `a.txt:20-21`: range\n3. `same.txt:1`: see: this has no type\n"
    .. "4. [question] `same.txt:2`: why?"):format(head:sub(1, 10))
  eq("send\n-b\nb1\n\27[200~" .. want .. "\27[201~", read(tmp .. "/rex.argv"))
  eq(want, read(repo .. "/.git/review-last-batch.md"))
  eq(want, clipboard)
  eq({ 2, head, {} }, { state().round, state().prev_head_sha, state().comments })
end

function tests.failed_send_keeps_the_comments()
  new_repo({ agent_block = "b1" })
  comment("a.txt", "10G", "issue", "x")
  write(tmp .. "/fail", {})
  answer(1)
  press(" Rs")
  eq({ 1, 1 }, { state().round, #state().comments })
  answer(2)
  press(" Rs")
  eq({ 2, 0 }, { state().round, #state().comments })
  new_repo({ kind = "pr", pr_number = 7 })
  comment("a.txt", "10G", "issue", "x")
  answer("COMMENT")
  press(" Rs")
  eq({ 1, 1 }, { state().round, #state().comments })
  os.remove(tmp .. "/fail")
end

function tests.github_payload()
  new_repo({ kind = "pr", pr_number = 7 })
  comment("a.txt", "10G", "issue", "on a change")
  comment("a.txt", "7GVj", "nit", "in the context")
  comment("a.txt", "12GVjj", "nit", "leaves the hunk")
  comment("new name.txt", "gg", "suggestion", "renamed file")
  comment("new name.txt", "20G", "nit", "unchanged part of a renamed file")
  comment("z.txt", "3G", "question", "new file")
  answer("REQUEST_CHANGES")
  press(" Rs")
  eq("api\n--method\nPOST\nrepos/{owner}/{repo}/pulls/7/reviews\n--input\n-", read(tmp .. "/gh.argv"))
  local p = vim.json.decode(read(tmp .. "/gh.stdin"))
  eq({ head, "REQUEST_CHANGES" }, { p.commit_id, p.event })
  eq({
    { path = "a.txt", line = 8, side = "RIGHT", start_line = 7, start_side = "RIGHT", body = "**nit:** in the context" },
    { path = "a.txt", line = 10, side = "RIGHT", body = "**issue:** on a change" },
    { path = "new name.txt", line = 1, side = "RIGHT", body = "**suggestion:** renamed file" },
    { path = "z.txt", line = 3, side = "RIGHT", body = "**question:** new file" },
  }, p.comments)
  eq("Comments outside the diff:\n\n- `a.txt:12-14` **nit:** leaves the hunk\n"
    .. "- `new name.txt:20` **nit:** unchanged part of a renamed file", p.body)
  eq(0, #state().comments)

  answer("APPROVE") -- nothing to say but LGTM
  press(" Rs")
  eq({ event = "APPROVE", commit_id = head }, vim.json.decode(read(tmp .. "/gh.stdin")))
end

function tests.jump_and_remove()
  new_repo({})
  comment("z.txt", "2G", "nit", "c")
  comment("a.txt", "20GVj", "nit", "b")
  comment("a.txt", "10G", "nit", "a")
  local function at() return vim.fs.basename(vim.fn.bufname()) .. ":" .. vim.fn.line(".") end
  press("gg nr")
  eq("a.txt:10", at())
  press("<C-n>")
  eq("a.txt:20", at())
  press("<C-n>")
  eq("z.txt:2", at())
  press("<C-n>")
  eq("a.txt:10", at())
  press("<C-p>")
  eq("z.txt:2", at())
  answer(2)
  press(" Rl")
  eq("a.txt:20", at())
  press("j Rx")
  eq({ "z.txt:2-2", "a.txt:10-10" }, where())
  press(" Rx")
  eq(2, #state().comments)
end

function tests.comments_without_a_review_leave_no_state()
  new_repo()
  comment("a.txt", "10G", "nit", "x")
  eq(nil, state().head_sha)
  press(" Rx")
  eq(0, vim.fn.filereadable(repo .. "/.git/review-state.json"))
  comment("a.txt", "10G", "nit", "x")
  press(" Rs")
  eq(0, vim.fn.filereadable(repo .. "/.git/review-state.json"))
  eq("", vim.wo.winbar)
end

function tests.only_repo_files_can_be_commented()
  new_repo({})
  for _, name in ipairs({ "diffview://x/a.txt", tmp .. "/gitconfig" }) do
    comment(name, "", "nit", "x")
    eq(0, #state().comments)
  end
end

function tests.winbar()
  new_repo({})
  vim.cmd.edit("a.txt")
  eq("[REVIEW · 0 comments · R1 · 50% off]", vim.api.nvim_eval_statusline(vim.wo.winbar, { use_winbar = true }).str)
  vim.cmd("vnew") -- not a file
  vim.bo.buftype = "nofile"
  vim.wo.winbar = "somebody else's"
  ReviewMode.refresh()
  eq("somebody else's", vim.wo.winbar)
  vim.cmd("close")
  os.remove(repo .. "/.git/review-state.json") -- `review done` in another pane
  vim.cmd("doautocmd FocusGained")
  eq("", vim.wo.winbar)
end

local failed = 0
for name, test in vim.spairs(tests) do
  local ok, err = xpcall(test, debug.traceback)
  io.write((ok and "ok   " or "FAIL ") .. name .. (ok and "" or "\n" .. err .. "\n" .. table.concat(messages, "\n")), "\n")
  messages = {}
  if not ok then failed = failed + 1 end
end
vim.fn.delete(tmp, "rf")
os.exit(failed == 0 and 0 or 1)
