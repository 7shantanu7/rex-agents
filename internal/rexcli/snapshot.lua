-- snapshot() reads every terminal pane of every session on one Rex server:
-- its Program Status records and, for panes that have any, the foreground
-- process, the title and the folder. mission runs it with `rex [-S HOST] do`,
-- either once (snapshot_once.lua) or as a feed (feed.lua), so a host costs
-- one connection, however many panes it has.
--
-- rex.call returns (value, err) rather than raising. A session must be
-- attached before its blocks can be read. Only the fields mission uses are
-- kept, to keep each line small.
local T = "com.superlogical.terminal"

local function try(method, sid, bid)
  local ok, v = pcall(rex.block.call, T, method, { session_id = sid, block_id = bid })
  if ok then return v end
  return nil
end

local function snapshot()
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
        local e = { block_id = b.block_id, window_id = b.window_id, flavor = b.flavor }
        if st and st.records and #st.records > 0 then
          e.program_status = st
          local p = try("process", s.session_id, b.block_id)
          local fg = p and p.foreground
          if fg then
            e.process = { foreground = { name = fg.name, cwd = fg.cwd, argv0 = fg.argv0, invoked_path = fg.invoked_path } }
          end
          local t = try("title", s.session_id, b.block_id)
          if t then e.title = { title = t.title } end
          e.pwd = try("pwd", s.session_id, b.block_id)
        end
        blocks[#blocks + 1] = e
      end
    end
    out[#out + 1] = { session_id = s.session_id, blocks = blocks }
  end
  return { sessions = out }
end
