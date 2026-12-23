-- gophertube quality switcher for mpv.
--
-- Changes the YouTube stream quality mid-playback without restarting mpv.
-- Newer mpv lists every YouTube format as an edition, so switching is picking
-- another one. Otherwise it sets mpv's ytdl-format property, reloads the
-- current playlist entry and resumes where you were.
--
-- Default keys: - lower, + or = higher, h list.
-- Rebind in input.conf with:
--   KEY script-binding gophertube/quality-down
--   KEY script-binding gophertube/quality-up
--   KEY script-binding gophertube/quality-menu

local mp = require "mp"
local utils = require "mp.utils"
local options = require "mp.options"
local has_input, input = pcall(require, "mp.input")

local opts = { heights = "1080p/720p/480p/360p", current = "" }
options.read_options(opts, "gophertube")

local heights = {} -- highest first
for h in opts.heights:gmatch("%d+") do
    heights[#heights + 1] = tonumber(h)
end
table.sort(heights, function(a, b) return a > b end)

local idx = 1
local current = tonumber(opts.current:match("%d+") or "")
for i, h in ipairs(heights) do
    if h == current then idx = i end
end

-- The playlist entry being reloaded, the position to resume it at (nil for
-- live streams).
local pending
local switched -- the playlist entry whose edition was picked
local settle -- timer that forgets pending once playback holds

-- Just after a switch the player waits for only a little buffered video before
-- going on, rather than the usual few seconds; the usual wait returns shortly.
local quick_wait = 0.7
local usual_wait
local wait_timer

local function quick_resume()
    if not usual_wait then
        usual_wait = mp.get_property_number("cache-pause-wait")
    end
    if not usual_wait or usual_wait <= quick_wait then return end
    mp.set_property_number("cache-pause-wait", quick_wait)
    if wait_timer then wait_timer:kill() end
    wait_timer = mp.add_timeout(8, function()
        mp.set_property_number("cache-pause-wait", usual_wait)
        wait_timer = nil
    end)
end

local function stop_settle()
    if settle then settle:kill() end
    settle = nil
end

-- Must match qualityFormat in player.go.
local function format_for(h)
    return string.format("bestvideo[height<=%d]+bestaudio/best[height<=%d]", h, h)
end

-- The ids of the video's HLS formats. Seeking in those can hang.
local function hls_formats()
    local result = mp.get_property_native("user-data/mpv/ytdl/json-subprocess-result")
    local json = result and result.stdout and utils.parse_json(result.stdout)
    local ids = {}
    for _, f in ipairs(json and json.formats or {}) do
        if (f.protocol or ""):find("^m3u8") then ids[f.format_id] = true end
    end
    return ids
end

local function current_entry()
    local i = mp.get_property_number("playlist-playing-pos", -1)
    if i < 0 then return nil end
    return mp.get_property_number("playlist/" .. i .. "/id")
end

-- The non-HLS edition with the tallest video no higher than h, preferring h264
-- (cheap to decode) unless VP9 is less than half its bitrate (much quicker to
-- buffer, so seeks are quicker) and VP9 is allowed, and then the lowest bitrate.
local function edition_for(h)
    local best
    local cands = {}
    local hls = hls_formats()
    for _, e in ipairs(mp.get_property_native("edition-list") or {}) do
        local title = e.title or ""
        local height = tonumber(title:match("%d+x(%d+)"))
        if height and height <= h and not hls[title:match("^%s*(%S+)")] then
            local c = {
                id = e.id,
                height = height,
                h264 = title:find("h264", 1, true) and 1 or 0,
                vp9 = title:find("vp9", 1, true) and true or false,
                kbps = tonumber(title:match("(%d+) kbps")) or math.huge,
            }
            if not best or c.height > best.height
                or c.height == best.height and (c.h264 > best.h264
                    or c.h264 == best.h264 and c.kbps < best.kbps) then
                best = c
            end
            cands[#cands + 1] = c
        end
    end
    -- h264 is much bigger than VP9 at 1080p and up: take VP9 then.
    if best and best.h264 == 1 and mp.get_opt("gophertube-vp9") ~= "no" then
        for _, c in ipairs(cands) do
            if c.vp9 and c.height == best.height and c.kbps * 2 < best.kbps then
                best = c
            end
        end
    end
    return best and best.id
end

local function switch_to(i)
    local h = heights[i]
    if not h then return end
    if i == idx then
        mp.osd_message("Quality: " .. h .. "p")
        return
    end

    local entry = current_entry()
    if not entry then return end

    -- While an earlier switch is still loading there is no time-pos yet, so
    -- keep the position that switch saved.
    local pos = mp.get_property_number("time-pos")
    local duration = mp.get_property_number("duration")
    if pos then
        local live = not (duration and duration > 0) -- reload at the live edge
        pending = { entry = entry, pos = not live and pos or nil }
    elseif not pending or pending.entry ~= entry then
        pending = { entry = entry }
    end

    stop_settle()
    quick_resume()
    idx = i
    mp.set_property("ytdl-format", format_for(h)) -- also for later videos
    local edition = edition_for(h)
    if edition then
        switched = entry
        mp.set_property_number("edition", edition)
    else
        mp.commandv("playlist-play-index", "current")
    end
    mp.osd_message("Switching to " .. h .. "p...", 3)
end

-- Resume only the entry that was reloaded: skipping to another video while it
-- loads must not move that one.
mp.add_hook("on_load", 50, function()
    -- Edition numbers differ between videos, so don't carry one over.
    if switched and current_entry() ~= switched then
        switched = nil
        mp.set_property("edition", "auto")
    end
    if not pending then return end
    if current_entry() == pending.entry then
        if not pending.pos then return end
        mp.set_property("file-local-options/start", tostring(pending.pos))
    else
        pending = nil
    end
end)

-- A refused stream can still report that playback started and then fail, so
-- only call the reload done once it has lasted a few seconds.
mp.register_event("playback-restart", function()
    if not pending then return end
    stop_settle()
    settle = mp.add_timeout(5, function() pending = nil end)
end)

local function step(by)
    local i = idx + by
    if heights[i] then
        switch_to(i)
    else
        mp.osd_message((by > 0 and "Lowest" or "Highest") .. " quality: " .. heights[idx] .. "p")
    end
end

local function menu()
    if not (has_input and input.select) then
        mp.osd_message("The quality list needs mpv 0.39 or newer; use - and +", 4)
        return
    end
    local items = {}
    for i, h in ipairs(heights) do
        items[i] = h .. "p" .. (i == idx and "  (current)" or "")
    end
    input.select({
        prompt = "Quality:",
        items = items,
        default_item = idx,
        submit = switch_to,
    })
end

mp.add_key_binding("-", "quality-down", function() step(1) end)
mp.add_key_binding("+", "quality-up", function() step(-1) end)
mp.add_key_binding("=", "quality-up-unshifted", function() step(-1) end)
mp.add_key_binding("h", "quality-menu", menu)
