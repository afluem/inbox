# /// script
# requires-python = ">=3.12"
# dependencies = [
#   "langchain==1.5.3",
#   "langchain-anthropic==1.9.0",
#   "langchain-mcp-adapters==0.3.2",
#   "mcp==1.30.0",
# ]
#
# [tool.uv]
# exclude-newer = "2026-12-10T00:00:00Z"
# ///

import asyncio

from connect import INSTRUCTIONS, LONGEST_CALL, SERVER, sign_in, task
from langchain.agents import create_agent
from langchain_mcp_adapters.client import MultiServerMCPClient


async def main() -> None:
    inbox = {"transport": "streamable_http", "url": SERVER, "auth": await sign_in(), "timeout": LONGEST_CALL}
    tools = await MultiServerMCPClient({"inbox": inbox}).get_tools()
    agent = create_agent("anthropic:claude-opus-5-6", tools, system_prompt=INSTRUCTIONS)
    result = await agent.ainvoke({"messages": [{"role": "user", "content": task()}]})
    print(result["messages"][-1].text)


asyncio.run(main())
