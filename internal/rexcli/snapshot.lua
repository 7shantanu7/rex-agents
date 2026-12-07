-- Reads every terminal pane of every session on one Rex server in one call:
-- its Program Status records and, for panes that have any, the foreground
-- process, the title and the folder. mission runs it with `rex [-S HOST] do -e`,
-- so a remote host costs one SSH connection per collect.
--
-- rex.call returns (value, err) rather than raising. A session must be
-- attached before its blocks can be read.
local T = "com.superlogical.terminal"

local function try(method, sid, bid)
  local ok, v = pcall(rex.block.call, T, method, { session_id = sid, block_id = bid })
  if ok then return v end
  return nil
end

local list, err = rex.call("session.list")
if list == nil then error(err, 0) end

local out = {}
for _, s in ipairs(list.sessions or {}) do
  local blocks = {}
  rex.call("session.attach", { session_id = s.session_id })
  local bl = rex.call("session.list_blocks", { session_id = s.session_id })
  for _, b in ipairs((bl and bl.blocks) or {}) do
    if string.sub(b.flavor or "", 1, #T) == T then
      local st = try("program_status", s.session_id, b.block_id)
      local e = { block_id = b.block_id, window_id = b.window_id, flavor = b.flavor, program_status = st }
      if st and st.records and #st.records > 0 then
        e.process = try("process", s.session_id, b.block_id)
        e.title = try("title", s.session_id, b.block_id)
        e.pwd = try("pwd", s.session_id, b.block_id)
      end
      blocks[#blocks + 1] = e
    end
  end
  out[#out + 1] = { session_id = s.session_id, blocks = blocks }
end
return { sessions = out }
