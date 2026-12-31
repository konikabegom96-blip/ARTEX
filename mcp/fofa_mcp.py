#!/usr/bin/env python3
# -*- coding: utf-8 -*-
"""FOFA MCP Server — 资产测绘查询（stdio 传输）。

为什么自己写而不用现成的：
    社区那几个 fofa-mcp 都靠 `npx` / `pip install` 拉依赖，而 ARTEX 是离线
    便携包（自带 python313 运行时），装不了外网包。这里只用标准库
    （urllib/json），拷过去就能跑。

配置（在 MCP 页面新增一条）：
    transport  stdio
    command    <ARTEX>/data/tools/python313/python.exe
    args       ["<ARTEX>/data/tools/mcp/fofa_mcp.py"]
    env        {"FOFA_EMAIL": "you@example.com", "FOFA_KEY": "你的API Key"}

    Linux/macOS 把 python.exe 换成 python3/或自带解释器路径。

    FOFA key 在 https://fofa.info/userInfo 的「个人中心」拿。

提供的工具：
    fofa_search   按 FOFA 语法查资产，返回 host/ip/port/title/domain 等
    fofa_account  查账号剩余额度（先用它确认 key 有效，再跑查询）

协议：MCP over stdio，JSON-RPC 2.0，每行一条消息。
"""

import base64
import json
import os
import sys
import urllib.error
import urllib.parse
import urllib.request

API = "https://fofa.info/api/v1/search/all"
ACCOUNT_API = "https://fofa.info/api/v1/info/my"

EMAIL = os.environ.get("FOFA_EMAIL", "").strip()
KEY = os.environ.get("FOFA_KEY", "").strip()

# 单次最大返回条数。FOFA 单页上限 10000，但一次吐一万条会把 agent 的
# 上下文撑爆 —— 8500 是常见的安全线，这里再压到 2000，需要更多就让
# agent 翻页或收紧语法。
MAX_SIZE = 2000
DEFAULT_SIZE = 100


# ────────────────────────── MCP 骨架 ──────────────────────────

def send(msg):
    """写一条 JSON-RPC 消息到 stdout（一行一条）。"""
    sys.stdout.write(json.dumps(msg, ensure_ascii=False) + "\n")
    sys.stdout.flush()


def ok(mid, result):
    send({"jsonrpc": "2.0", "id": mid, "result": result})


def err(mid, code, message):
    send({"jsonrpc": "2.0", "id": mid, "error": {"code": code, "message": message}})


TOOLS = [
    {
        "name": "fofa_search",
        "description": (
            "【FOFA 资产测绘】用 FOFA 语法查询互联网资产，返回 host/ip/port/title/domain/server 等字段。\n"
            "常用语法：\n"
            "  app=\"nginx\"                 按应用指纹\n"
            "  domain=\"example.com\"        按域名\n"
            "  ip=\"1.2.3.0/24\"             按网段\n"
            "  cert=\"example.com\"          按证书（可挖同证书的其他资产）\n"
            "  title=\"后台\"                按标题\n"
            "  body=\"powered by\"           按正文\n"
            "  组合：app=\"thinkphp\" && country=\"CN\"\n"
            "适合在侦察阶段铺开资产面、找旁站、找同证书资产。"
        ),
        "inputSchema": {
            "type": "object",
            "properties": {
                "query": {"type": "string", "description": "FOFA 查询语法，如 app=\"nginx\" && country=\"CN\""},
                "size": {"type": "integer", "description": f"返回条数，默认 {DEFAULT_SIZE}，上限 {MAX_SIZE}"},
                "page": {"type": "integer", "description": "页码，从 1 开始，默认 1"},
                "fields": {
                    "type": "string",
                    "description": "返回字段，逗号分隔。默认 host,ip,port,title,domain,server。"
                                   "可选：protocol,country,province,city,os,header,banner,cert",
                },
                "full": {
                    "type": "boolean",
                    "description": "true 返回完整 JSON（含 header/banner 等大字段，消耗上下文多）；默认 false 只返回表格",
                },
            },
            "required": ["query"],
        },
    },
    {
        "name": "fofa_account",
        "description": "【FOFA 账号】查当前 API key 对应的账号信息与剩余 F 点。配置完先跑这个确认 key 有效。",
        "inputSchema": {"type": "object", "properties": {}},
    },
]


def http_get(url, params, timeout=30):
    qs = urllib.parse.urlencode(params)
    req = urllib.request.Request(url + "?" + qs, headers={"User-Agent": "ARTEX-FOFA-MCP/1.0"})
    with urllib.request.urlopen(req, timeout=timeout) as r:
        return json.loads(r.read().decode("utf-8", "replace"))


def require_creds():
    if not EMAIL or not KEY:
        raise RuntimeError(
            "未配置 FOFA 凭据。请在 MCP 服务器的 env 里填 "
            'FOFA_EMAIL 和 FOFA_KEY（key 在 fofa.info 个人中心获取）。'
        )


# ────────────────────────── 工具实现 ──────────────────────────

def tool_search(args):
    require_creds()
    query = (args.get("query") or "").strip()
    if not query:
        raise RuntimeError("query 不能为空")

    size = int(args.get("size") or DEFAULT_SIZE)
    size = max(1, min(size, MAX_SIZE))
    page = max(1, int(args.get("page") or 1))
    fields = (args.get("fields") or "host,ip,port,title,domain,server").strip()
    full = bool(args.get("full"))

    params = {
        "email": EMAIL,
        "key": KEY,
        "qbase64": base64.b64encode(query.encode("utf-8")).decode("ascii"),
        "size": size,
        "page": page,
        "fields": fields,
    }
    if full:
        params["full"] = "true"

    data = http_get(API, params)

    if data.get("error"):
        raise RuntimeError("FOFA 返回错误：%s" % data.get("errmsg", "未知错误"))

    results = data.get("results") or []
    cols = [c.strip() for c in fields.split(",")]

    lines = [
        "查询: %s" % query,
        "命中总数: %s · 本次返回: %d 条（第 %d 页）· 消耗 F 点: %s"
        % (data.get("size", "?"), len(results), page, data.get("consumed_fpoint", "?")),
        "",
    ]

    if not results:
        lines.append("（无结果。检查语法，或该语法下确实没有资产。）")
        return "\n".join(lines)

    # 表格化：列宽按内容自适应，但单列最多 60 字符（banner 类字段会很长）
    def cell(v):
        s = "" if v is None else str(v)
        s = s.replace("\n", " ").replace("\r", " ").strip()
        return s if len(s) <= 60 else s[:57] + "..."

    rows = [[cell(v) for v in row] for row in results]
    widths = [len(c) for c in cols]
    for row in rows:
        for i, v in enumerate(row[: len(cols)]):
            widths[i] = max(widths[i], min(len(v), 60))

    header = " | ".join(c.ljust(widths[i]) for i, c in enumerate(cols))
    lines.append(header)
    lines.append("-" * len(header))
    for row in rows:
        padded = []
        for i in range(len(cols)):
            v = row[i] if i < len(row) else ""
            padded.append(v.ljust(widths[i]))
        lines.append(" | ".join(padded))

    if data.get("size") and isinstance(data["size"], str):
        lines.append("")
        lines.append("提示：总数可能被截断，可用 page 参数翻页，或用更精确的语法收窄。")

    return "\n".join(lines)


def tool_account(_args):
    require_creds()
    data = http_get(ACCOUNT_API, {"email": EMAIL, "key": KEY})
    if data.get("error"):
        raise RuntimeError("FOFA 返回错误：%s" % data.get("errmsg", "key 可能无效"))
    keep = ["email", "username", "fofa_point", "remain_free_point", "vip_level", "isvip", "message"]
    out = {k: data[k] for k in keep if k in data}
    return "FOFA 账号信息：\n" + json.dumps(out, ensure_ascii=False, indent=2)


HANDLERS = {"fofa_search": tool_search, "fofa_account": tool_account}


# ────────────────────────── 主循环 ──────────────────────────

def handle(msg):
    method = msg.get("method")
    mid = msg.get("id")

    if method == "initialize":
        ok(mid, {
            "protocolVersion": "2024-11-05",
            "capabilities": {"tools": {}},
            "serverInfo": {"name": "fofa", "version": "1.0.0"},
        })
        return

    if method == "notifications/initialized":
        return  # 通知不需要回复

    if method == "tools/list":
        ok(mid, {"tools": TOOLS})
        return

    if method == "tools/call":
        params = msg.get("params") or {}
        name = params.get("name")
        args = params.get("arguments") or {}
        fn = HANDLERS.get(name)
        if not fn:
            err(mid, -32602, "未知工具: %s" % name)
            return
        try:
            text = fn(args)
            ok(mid, {"content": [{"type": "text", "text": text}]})
        except urllib.error.URLError as e:
            err(mid, -32000, "网络错误（检查能否访问 fofa.info）：%s" % e)
        except Exception as e:
            err(mid, -32000, str(e))
        return

    if method == "ping":
        ok(mid, {})
        return

    if mid is not None:
        err(mid, -32601, "未实现的方法: %s" % method)


def main():
    # MCP stdio is UTF-8 on every platform. Windows otherwise defaults to the
    # console code page (for example cp936), which turns Chinese tool output
    # into non-JSON-RPC bytes and can fail to decode Chinese input.
    for stream in (sys.stdin, sys.stdout, sys.stderr):
        try:
            stream.reconfigure(encoding="utf-8")
        except (AttributeError, ValueError, OSError):
            pass
    for line in sys.stdin:
        line = line.strip()
        if not line:
            continue
        try:
            msg = json.loads(line)
        except json.JSONDecodeError:
            continue
        try:
            handle(msg)
        except Exception as e:  # 单条消息出错不能拖垮整个 server
            mid = msg.get("id") if isinstance(msg, dict) else None
            if mid is not None:
                err(mid, -32603, "内部错误: %s" % e)


if __name__ == "__main__":
    main()
