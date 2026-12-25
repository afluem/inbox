# /// script
# requires-python = ">=3.12"
# dependencies = [
#   "pydantic-ai-slim[anthropic,mcp]==2.80.0",
#   "mcp==2.3.0",
# ]
#
# [tool.uv]
# exclude-newer = "2026-12-10T00:00:00Z"
# ///

import asyncio

from connect import LONGEST_CALL, SERVER, sign_in, task
from pydantic_ai import Agent
from pydantic_ai.mcp import MCPToolset


async def main() -> None:
    inbox = MCPToolset(SERVER, auth=await sign_in(), include_instructions=True, read_timeout=LONGEST_CALL)
    agent = Agent("anthropic:claude-opus-5-6", toolsets=[inbox])
    result = await agent.run(task())
    print(result.output)


asyncio.run(main())
