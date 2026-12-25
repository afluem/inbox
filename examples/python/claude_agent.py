# /// script
# requires-python = ">=3.12"
# dependencies = [
#   "claude-agent-sdk==0.2.190",
#   "mcp==2.3.0",
# ]
#
# [tool.uv]
# exclude-newer = "2026-12-10T00:00:00Z"
# ///

import asyncio

from claude_agent_sdk import ClaudeAgentOptions, ResultMessage, query
from connect import LONGEST_CALL, SERVER, access_token, task


async def main() -> None:
    token = await access_token()
    inbox = {
        "type": "http",
        "url": SERVER,
        "headers": {"Authorization": f"Bearer {token}"} if token else {},
        "timeout": LONGEST_CALL * 1000,
        "alwaysLoad": True,
    }
    options = ClaudeAgentOptions(
        model="claude-opus-5-6",
        mcp_servers={"inbox": inbox},
        tools=[],
        allowed_tools=["mcp__inbox"],
        setting_sources=[],
    )
    async for message in query(prompt=task(), options=options):
        if isinstance(message, ResultMessage):
            if message.is_error:
                raise SystemExit(f"the agent stopped: {message.subtype}")
            print(message.result)


asyncio.run(main())
