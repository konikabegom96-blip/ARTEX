# Optional MCP scripts

## FOFA

`fofa_mcp.py` is a standard-library stdio MCP server for FOFA asset
intelligence. It exposes `fofa_search` and `fofa_account`.

The normal way to use FOFA in this merge is the built-in `fofa_search` /
`fofa_account` tools (see `docs/WIN-PACK-MERGE.zh-CN.md`). They run on the
panel and work under the required sandbox without starting a stdio process.

The MCP script is for external MCP clients and deployments that allow local
stdio MCP servers. On first start ARTEX seeds a disabled `FOFA` MCP row with
an empty `FOFA_EMAIL` / `FOFA_KEY` environment. Fill both values on the MCP
page, verify the command (`python3` on Unix, `python` on Windows) and enable
the row. Never put a real key in the repository.

Under `ARTEX_SANDBOX=required` the panel refuses to start stdio MCP servers
for agents. Task-scoped stdio MCP uses administrator-owned runner profiles,
which do not take credentials from the database row and reject
credential-style environment names. Use the native FOFA tools there.
