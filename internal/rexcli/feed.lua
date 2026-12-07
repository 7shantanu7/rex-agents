-- The feed: print a snapshot as one JSON line now, and again shortly after
-- anything that can change the list, but only when it differs from the last
-- one. Runs with `rex do --all` until mission stops it. A timer re-reads every
-- REFRESH_SECONDS (default 30) in case an event was missed; it prints only if
-- something changed.
local last, pending = nil, false

local function emit()
  pending = false
  local ok, snap = pcall(snapshot)
  local line = rex.json.encode(ok and snap or { error = tostring(snap) })
  if line ~= last then
    last = line
    io.write(line, "\n")
    io.flush()
  end
end

local function soon()
  if not pending then
    pending = true
    rex.after(0.15, emit)
  end
end

for _, ev in ipairs({
  "terminal.program_status_changed", "terminal.program_status_removed", "terminal.title_changed",
  "block_created", "block_closed", "session_created", "session_destroyed",
}) do
  rex.on(ev, soon)
end
rex.every(REFRESH_SECONDS or 30, emit)
emit()
