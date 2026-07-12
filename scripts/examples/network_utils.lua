-- network_utils.lua - Network utilities
-- Demonstrates: os.execute for network operations, string parsing, io.popen

-- Check if host is reachable
local function ping_host(host)
    local cmd = string.format("ping -c 1 -W 2 %s 2>/dev/null", host)
    local result = os.execute(cmd)
    return result == 0
end

-- Get public IP (requires curl)
local function get_public_ip()
    local handle = io.popen("curl -s ifconfig.me 2>/dev/null")
    if handle then
        local ip = handle:read("*a")
        handle:close()
        return ip:gsub("%s+$", "")
    end
    return "unknown"
end

-- DNS lookup
local function dns_lookup(domain)
    local handle = io.popen(string.format("dig +short %s 2>/dev/null | head -1", domain))
    if handle then
        local ip = handle:read("*a")
        handle:close()
        return ip:gsub("%s+$", "")
    end
    return "unknown"
end

-- HTTP GET request
local function http_get(url)
    local handle = io.popen(string.format("curl -s %s 2>/dev/null", url))
    if handle then
        local body = handle:read("*a")
        handle:close()
        return body
    end
    return nil
end

print("Network Utilities Test")
print("======================")

-- Test DNS
local test_domain = "example.com"
local ip = dns_lookup(test_domain)
print(string.format("DNS %s -> %s", test_domain, ip))

-- Test connectivity
local reachable = ping_host("8.8.8.8")
print(string.format("Google DNS reachable: %s", tostring(reachable)))

-- Get public IP
local public_ip = get_public_ip()
print(string.format("Public IP: %s", public_ip))

-- Simple HTTP request
local html = http_get("http://ipinfo.io/ip")
if html then
    print(string.format("External IP check: %s", html:gsub("%s+$", "")))
end
