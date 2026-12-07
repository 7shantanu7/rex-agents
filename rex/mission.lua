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
    -- A narrow column split off the right side of the current pane.
    local split, err = rex.session.new_split{
      session_id = ctx.session_id,
      anchor_id = ctx.block_id,
      direction = "horizontal",
      side = "after",
      ratio = 0.7,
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
    -- "Autobalance splits" evens panes out just after one opens; set the
    -- border once that has happened, to keep the picker narrow.
    rex.exec({ "sleep", "0.3" }) -- config Lua has no rex.sleep; Rex keeps working meanwhile
    rex.session.resize_pane{
      session_id = ctx.session_id,
      direction = "horizontal",
      before_block_id = ctx.block_id,
      after_block_id = split.block_ids[1],
      ratio = 0.7,
    }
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
