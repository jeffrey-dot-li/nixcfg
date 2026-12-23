-- Reports every terminal block on the server, with the program status (OSC 7501)
-- and resume command (OSC 7577) of the ones that run pi. One `rex do` call
-- instead of two CLI calls per block.
local out = { blocks = {}, open = {} }
local list, err = rex.call("session.list")
if err ~= nil then error(err, 0) end
for _, s in ipairs(list.sessions or {}) do
  -- A block can only be called through a session this connection is attached to.
  local attached = rex.call("session.attach", { session_id = s.session_id })
  local function ask(block_id, method)
    local r = rex.call("block.method", { session_id = s.session_id, block_id = block_id, method = method })
    return r and r.records or {}
  end
  for _, w in ipairs(attached and attached.view.windows or {}) do
    for _, layer in ipairs(w.layers or {}) do
      for _, b in ipairs(layer.blocks or {}) do
        if b.creator_name == "com.superlogical.terminal" then
          out.open[#out.open + 1] = { block_id = b.block_id, rex_session_id = s.session_id, window_id = w.window_id, label = b.label }
          for _, r in ipairs(ask(b.block_id, "program_status")) do
            if r.app == "pi" then
              local rec = {
                block_id = b.block_id,
                window_id = w.window_id,
                window_label = w.label,
                rex_session_id = s.session_id,
                state = r.state,
                msg = r.msg,
                since = r.updated_at,
                pid = r.owner and r.owner.pid,
              }
              for _, c in ipairs(ask(b.block_id, "program_resume_records")) do
                if c.program == "pi" and c.owner and r.owner and c.owner.pid == r.owner.pid then
                  rec.command = c.command
                  rec.cwd = c.cwd
                end
              end
              out.blocks[#out.blocks + 1] = rec
              break
            end
          end
        end
      end
    end
  end
end
return out
