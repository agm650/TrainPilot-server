local levels = { DEBUG = true, INFO = true, WARN = true, ERROR = true }
local components = {
    api = true, control = true, station = true, store = true,
    railway = true, routes = true, auth = true, signals = true,
    audit = true, feedback = true, server = true, logging = true,
    diagnostics = true
}

function bounded_labels(tag, timestamp, record)
    if type(record["time"]) ~= "string" or type(record["msg"]) ~= "string" then
        return -1, timestamp, record
    end
    record["collector_level"] = levels[record["level"]] and record["level"] or "other"
    record["collector_component"] = components[record["component"]] and record["component"] or "other"
    return 2, timestamp, record
end
