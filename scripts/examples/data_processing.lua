-- data_processing.lua - Data processing patterns
-- Demonstrates: table operations, pattern matching, data transformation

-- Simple CSV parser
local function parse_csv(csv_str)
    local rows = {}
    local headers = nil
    local i = 0
    for line in csv_str:gmatch("[^\n]+") do
        i = i + 1
        local row = {}
        for field in line:gmatch("([^,]+)") do
            table.insert(row, field:match("^%s*(.-)%s*$"))
        end
        if i == 1 then
            headers = row
        else
            local record = {}
            for j, h in ipairs(headers) do
                record[h] = tonumber(row[j]) or row[j]
            end
            table.insert(rows, record)
        end
    end
    return rows, headers
end

-- Aggregate helper
local function aggregate(records, field)
    local sum = 0
    local count = 0
    for _, rec in ipairs(records) do
        if rec[field] then
            sum = sum + rec[field]
            count = count + 1
        end
    end
    return sum, count, count > 0 and (sum / count) or 0
end

-- Filter helper
local function filter(records, predicate)
    local result = {}
    for _, rec in ipairs(records) do
        if predicate(rec) then
            table.insert(result, rec)
        end
    end
    return result
end

-- Map helper
local function map(records, transform)
    local result = {}
    for _, rec in ipairs(records) do
        table.insert(result, transform(rec))
    end
    return result
end

print("Data Processing Test")
print("====================")

-- Create sample data
local csv_data = [[name,age,city
Alice,30,New York
Bob,25,San Francisco
Charlie,35,Seattle
Diana,28,Chicago]]

local records, headers = parse_csv(csv_data)
print("Parsed records:")
for i, rec in ipairs(records) do
    print(string.format("  %s: age=%d, city=%s", rec.name, rec.age, rec.city))
end

-- Aggregate
local total_age, count, avg = aggregate(records, "age")
print(string.format("\nAverage age: %.1f (from %d records)", avg, count))

-- Filter: people older than 28
local older = filter(records, function(r) return r.age > 28 end)
print(string.format("\nPeople older than 28: %d", #older))
for _, r in ipairs(older) do
    print("  " .. r.name .. " (" .. r.age .. ")")
end

-- Map: extract names
local names = map(records, function(r) return r.name end)
print("\nAll names: " .. table.concat(names, ", "))
