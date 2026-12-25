# /// script
# requires-python = ">=3.12"
# dependencies = [
#   "openai-agents==0.27.0",
#   "mcp==2.3.0",
# ]
#
# [tool.uv]
# exclude-newer = "2026-12-10T00:00:00Z"
# ///

import asyncio

from agents import Agent, Runner
from agents.mcp import MCPServerStreamableHttp
from connect import INSTRUCTIONS, LONGEST_CALL, SERVER, sign_in, task


async def main() -> None:
    async with MCPServerStreamableHttp(
        {"url": SERVER, "auth": await sign_in(), "sse_read_timeout": LONGEST_CALL},
        name="inbox",
        client_session_timeout_seconds=LONGEST_CALL,
    ) as inbox:
        agent = Agent(name="Inbox agent", instructions=INSTRUCTIONS, mcp_servers=[inbox])
        result = await Runner.run(agent, task())
        print(result.final_output)


asyncio.run(main())
