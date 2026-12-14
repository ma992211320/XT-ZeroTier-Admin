module("luci.controller.kjrouter", package.seeall)

function index()
    -- Preserve an existing VPN group; create it if the firmware has none.
    local vpn = entry({"admin", "vpn"})
    vpn.title = vpn.title or "VPN"
    vpn.target = vpn.target or firstchild()
    vpn.order = vpn.order or 45
    vpn.dependent = false
    local page = entry({"admin", "vpn", "kjrouter"}, call("action_page"), "XT网络管理", 65)
    page.dependent = false
    page.sysauth = "root"
    local api = entry({"admin", "vpn", "kjrouter", "api"}, call("action_api"))
    api.leaf = true
    api.sysauth = "root"
    -- Keep existing bookmarks and old cached clients working without a Services menu item.
    local old = entry({"admin", "services", "kjrouter"}, alias("admin", "vpn", "kjrouter"))
    old.hidden = true
    old.sysauth = "root"
    local oldapi = entry({"admin", "services", "kjrouter", "api"}, call("action_api"))
    oldapi.leaf = true
    oldapi.hidden = true
    oldapi.sysauth = "root"
end

function action_page()
    require("luci.template").render("kjrouter/legacy")
end

function action_api()
    local http = require "luci.http"
    local dispatcher = require "luci.dispatcher"
    local json = require "luci.jsonc"
    if not dispatcher.test_post_security() then return end
    local method = http.formvalue("method") or ""
    local allowed = {status=true, login=true, configure=true, sync=true, logout=true, update=true}
    local payload = http.formvalue("payload") or "{}"
    http.prepare_content("application/json")
    http.header("Cache-Control", "no-store")
    if not allowed[method] or #payload > 16384 then
        http.status(400, "Bad Request")
        http.write_json({ok=false, message="请求格式不正确"})
        return
    end
    local data = json.parse(payload)
    if type(data) ~= "table" then
        http.status(400, "Bad Request")
        http.write_json({ok=false, message="请求格式不正确"})
        return
    end
    local result = require("luci.util").ubus("kjrouter", method, data)
    http.write_json(result or {ok=false, message="插件服务未就绪，请稍候刷新或检查 rpcd 状态"})
end
