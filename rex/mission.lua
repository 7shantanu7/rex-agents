-- rex-mission-control: shortcuts and command palette actions for Rex.
-- Loaded from init.lua by install.sh. Set MISSION_KEY above the loading line
-- to change the picker key (or false for no key), MISSION_NEXT_KEY to bind
-- jumping to the next waiting session (e.g. "cmd+shift+n"), and MISSION_BIN
-- to override the binary.
local key = MISSION_KEY
if key == nil then key = "cmd+shift+m" end
local next_key = MISSION_NEXT_KEY
local bin = MISSION_BIN or (os.getenv("HOME") .. "/.local/bin/mission")

local function run_mission(args, label)
  local r = rex.exec(args)
  if r and not r.ok then
    error(r.stderr ~= "" and r.stderr or (label .. " exited " .. tostring(r.code)), 0)
  end
end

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
  name = "mission_next",
  title = "Mission: Jump to Next Waiting Session",
  description = "Jump directly to the oldest session that needs you or finished.",
  category = "Mission",
  keywords = "claude next waiting blocked done jump",
  run = function()
    run_mission({ bin, "next" }, "mission next")
  end,
}

rex.action{
  name = "mission_dock",
  title = "Mission: Open List in Every Tab",
  category = "Mission",
  run = function(ctx)
    run_mission({ bin, "dock", "--session", ctx.session_id }, "mission dock")
  end,
}

rex.action{
  name = "mission_undock",
  title = "Mission: Close List in Every Tab",
  category = "Mission",
  run = function(ctx)
    run_mission({ bin, "undock", "--session", ctx.session_id }, "mission undock")
  end,
}

rex.action{
  name = "mission_toggle_dock",
  title = "Mission: Toggle List in Every Tab",
  category = "Mission",
  keywords = "claude dock undock sidebar toggle",
  run = function(ctx)
    run_mission({ bin, "dock", "--toggle", "--session", ctx.session_id }, "mission dock --toggle")
  end,
}

if key then rex.bind(key, "mission_pick") end
if next_key then rex.bind(next_key, "mission_next") end
