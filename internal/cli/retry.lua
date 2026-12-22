-- gophertube: plays a video again if YouTube refuses it partway through.
-- It does so quietly: the screen just keeps showing Loading.

local mp = require "mp"

local max_retries = 5
local retries, resume = {}, {} -- by playlist entry
local failed, position, duration, settle

local function current_entry()
    local i = mp.get_property_number("playlist-playing-pos", -1)
    if i < 0 then return nil end
    return mp.get_property_number("playlist/" .. i .. "/id")
end

mp.observe_property("time-pos", "number", function(_, value)
    if value then position = value end
end)

mp.observe_property("duration", "number", function(_, value)
    duration = value
end)

mp.register_event("start-file", function()
    position, duration = nil, nil
end)

mp.register_event("playback-restart", function()
    local entry = current_entry()
    if settle then settle:kill() end
    -- A refused stream can report a start and then fail, so wait before
    -- forgetting the attempts.
    settle = mp.add_timeout(10, function()
        if entry then
            retries[entry], resume[entry] = nil, nil
        end
    end)
end)

mp.register_event("end-file", function(e)
    if settle then settle:kill() end
    -- A stream that is cut short can look like the end of the video; if there
    -- is a lot of it left, it was not.
    local cut = e.reason == "eof" and position and duration and duration - position > 10
    failed = (e.reason == "error" or cut) and e.playlist_entry_id or nil
end)

-- YouTube sometimes answers with 403. Without another try mpv would move on to
-- the next video, or quit.
mp.add_hook("on_after_end_file", 50, function()
    if not failed or (retries[failed] or 0) >= max_retries then return end
    for i = 0, mp.get_property_number("playlist-count", 0) - 1 do
        if mp.get_property_number("playlist/" .. i .. "/id") == failed then
            retries[failed] = (retries[failed] or 0) + 1
            if position and position > 1 then resume[failed] = position end
            mp.commandv("playlist-play-index", tostring(i))
            return
        end
    end
end)

mp.add_hook("on_load", 60, function()
    local entry = current_entry()
    if entry and resume[entry] then
        mp.set_property("file-local-options/start", tostring(resume[entry]))
    end
end)

