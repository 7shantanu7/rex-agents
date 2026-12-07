-- rex-mission-control: a key that opens the session picker.
-- Loaded from init.lua by install.sh. Set MISSION_KEY above the loading line
-- to change the key, or to false for no key. MISSION_BIN overrides the binary.
local key = MISSION_KEY
if key == nil then key = "cmd+shift+m" end
local bin = MISSION_BIN or (os.getenv("HOME") .. "/.local/bin/mission")

rex.action{
  name = "mission_pick",
  title = "Mission: Pick Session",
  description = "Open a list of every Claude Code session and jump to one.",
  category = "Mission",
  keywords = "claude sessions agents jump picker",
  run = function(ctx)
    local _, err = rex.session.new_split{
      session_id = ctx.session_id,
      anchor_id = ctx.block_id,
      direction = "vertical",
      side = "before",
      ratio = 0.35,
      focus = true,
      layout = rex.layout.block{
        flavor = "com.superlogical.terminal.shell",
        label = "mission-pick",
        options = {
          command = { bin, "watch", "--pick" },
          exit = { on_completion = true },
        },
      },
    }
    if err ~= nil then error(err, 0) end
  end,
}

rex.action{
  name = "mission_dock",
  title = "Mission: Open List in Every Tab",
  category = "Mission",
  run = function(ctx)
    local r = rex.exec({ bin, "dock", "--session", ctx.session_id })
    if r and not r.ok then error(r.stderr ~= "" and r.stderr or ("mission dock exited " .. tostring(r.code)), 0) end
  end,
}

if key then rex.bind(key, "mission_pick") end
