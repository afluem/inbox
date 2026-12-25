# /// script
# requires-python = ">=3.12"
# dependencies = [
#   "google-adk==2.16.0",
#   "mcp==2.3.0",
# ]
#
# [tool.uv]
# exclude-newer = "2026-12-10T00:00:00Z"
# ///

import asyncio

from connect import INSTRUCTIONS, LONGEST_CALL, SERVER, sign_in, task
from google.adk.agents import Agent
from google.adk.runners import InMemoryRunner
from google.adk.tools.mcp_tool import McpToolset, StreamableHTTPConnectionParams
from mcp.shared._httpx_utils import create_mcp_http_client


async def main() -> None:
    provider = await sign_in()

    def client(headers=None, timeout=None, auth=None):
        return create_mcp_http_client(headers, timeout, auth or provider)

    inbox = McpToolset(
        connection_params=StreamableHTTPConnectionParams(
            url=SERVER, timeout=30, sse_read_timeout=LONGEST_CALL, httpx_client_factory=client
        )
    )
    agent = Agent(name="inbox_agent", model="gemini-flash-latest", instruction=INSTRUCTIONS, tools=[inbox])
    async with InMemoryRunner(agent) as runner:
        for event in await runner.run_debug(task(), quiet=True):
            if event.is_final_response() and event.content:
                print("".join(part.text or "" for part in event.content.parts))


asyncio.run(main())
