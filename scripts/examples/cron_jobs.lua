-- cron_jobs.lua - Scheduled task utilities
-- Demonstrates: os.time, os.date, time calculations, scheduling patterns

-- Get current time info
local now = os.time()
local date_info = os.date("*t", now)

print("Current Time")
print("============")
print(string.format("Date: %04d-%02d-%02d", date_info.year, date_info.month, date_info.day))
print(string.format("Time: %02d:%02d:%02d", date_info.hour, date_info.min, date_info.sec))
print(string.format("Day of week: %d (1=Sun)", date_info.wday))
print(string.format("Unix timestamp: %d", now))

-- Check if it's business hours
local is_business_hours = (date_info.hour >= 9 and date_info.hour < 17)
local is_weekday = (date_info.wday >= 2 and date_info.wday <= 6)

print("\nSchedule Checks")
print("===============")
print(string.format("Business hours (9-17): %s", tostring(is_business_hours)))
print(string.format("Weekday: %s", tostring(is_weekday)))

-- Simple cron matching (conceptual)
local function matches_cron(field, value)
    if field == "*" then return true end
    if field:find(",") then
        for v in field:gmatch("[^,]+") do
            if tonumber(v) == value then return true end
        end
        return false
    end
    if field:find("-") then
        local start, stop = field:match("(%d+)-(%d+)")
        return value >= tonumber(start) and value <= tonumber(stop)
    end
    return tonumber(field) == value
end

-- Example: "0 9-17 * * 1-5" (every hour from 9-17, Mon-Fri)
local minute_match = matches_cron("0", date_info.min)
local hour_match = matches_cron("9-17", date_info.hour)
local day_match = matches_cron("1-5", date_info.wday - 1)

print("\nCron Example: '0 9-17 * * 1-5'")
print(string.format("Minute match: %s", tostring(minute_match)))
print(string.format("Hour match: %s", tostring(hour_match)))
print(string.format("Day match: %s", tostring(day_match)))
print(string.format("Would execute: %s", tostring(minute_match and hour_match and day_match)))
