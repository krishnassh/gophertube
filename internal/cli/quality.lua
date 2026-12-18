-- gophertube quality switcher for mpv.
--
-- Changes the YouTube stream quality mid-playback without restarting mpv:
-- it sets mpv's ytdl-format property, reloads the current URL in the same
-- mpv process and seeks back to where you were.
--
-- Default keys: Alt+q = next quality (lower), Alt+Q = previous (higher).
-- Rebind in input.conf with:
--   KEY script-binding gophertube/quality-down
--   KEY script-binding gophertube/quality-up

local mp = require "mp"
local options = require "mp.options"

local opts = { heights = "1080p/720p/480p/360p", current = "" }
options.read_options(opts, "gophertube")

local heights = {}
for h in opts.heights:gmatch("%d+") do
    heights[#heights + 1] = tonumber(h)
end
table.sort(heights, function(a, b) return a > b end)

local idx = 0
local current = tonumber(opts.current:match("%d+") or "")
for i, h in ipairs(heights) do
    if h == current then idx = i end
end

-- Must match qualityFormat in player.go.
local function format_for(h)
    return string.format("bestvideo[height<=%d]+bestaudio/best[height<=%d]", h, h)
end

local function switch_to(i)
    if #heights == 0 then return end
    i = ((i - 1) % #heights) + 1
    idx = i
    local h = heights[i]
    local fmt = format_for(h)
    if mp.get_property("ytdl-format") == fmt then
        mp.osd_message("Quality: " .. h .. "p")
        return
    end

    local path = mp.get_property("path")
    if not path then return end
    local pos = mp.get_property_number("time-pos")
    local duration = mp.get_property_number("duration")

    mp.set_property("ytdl-format", fmt)

    -- Live streams have no fixed duration; for them just reload at the live edge.
    if pos and duration and duration > 0 then
        local function seek_back()
            mp.unregister_event(seek_back)
            mp.commandv("seek", tostring(pos), "absolute", "exact")
        end
        mp.register_event("file-loaded", seek_back)
    end

    mp.commandv("loadfile", path, "replace")
    mp.osd_message("Switching to " .. h .. "p...", 3)
end

mp.add_key_binding("Alt+q", "quality-down", function() switch_to(idx + 1) end)
mp.add_key_binding("Alt+Q", "quality-up", function() switch_to(idx - 1) end)
