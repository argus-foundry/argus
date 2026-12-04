import { Server } from "@modelcontextprotocol/sdk/server/index.js";
import {
  ListToolsRequestSchema,
  CallToolRequestSchema,
} from "@modelcontextprotocol/sdk/types.js";
const textResult = (text) => ({ content: [{ type: "text", text }] });
const emptySchema = {
  type: "object",
  properties: {},
  additionalProperties: false,
};
const managedTools = [
  {
    name: "browser_job_start",
    description:
      "Start an owned browser job. Headless by default; headed requires an explicit user request. Finish before changing mode.",
    inputSchema: {
      type: "object",
      properties: { headed: { type: "boolean" } },
      additionalProperties: false,
    },
  },
  {
    name: "browser_job_finish",
    description:
      "Finish browser work and close its owned context and browser. Call after success or failure.",
    inputSchema: emptySchema,
  },
  {
    name: "browser_job_renew",
    description:
      "Renew an open job for one finite inactivity interval during user-requested inspection.",
    inputSchema: emptySchema,
  },
  {
    name: "browser_close",
    description: "Close the owned browser job.",
    inputSchema: emptySchema,
  },
];
export async function createManagedServer({ jobs, backend, event = () => {} }) {
  const server = new Server(
    { name: "argus-browser", version: "1" },
    { capabilities: { tools: {} } },
  );
  server.setRequestHandler(ListToolsRequestSchema, async () => {
    const result = await backend.listTools();
    return {
      tools: [
        ...result.tools.filter(
          (tool) => !managedTools.some((own) => own.name === tool.name),
        ),
        ...managedTools,
      ],
    };
  });
  server.setRequestHandler(CallToolRequestSchema, async (request, extra) => {
    const { name, arguments: args = {} } = request.params;
    try {
      if (managedTools.some((tool) => tool.name === name)) {
        const allowed = name === "browser_job_start" ? ["headed"] : [];
        if (
          Object.keys(args).some((key) => !allowed.includes(key)) ||
          (args.headed !== undefined && typeof args.headed !== "boolean")
        )
          return {
            ...textResult("Invalid managed browser arguments"),
            isError: true,
          };
        if (name === "browser_job_start") {
          await jobs.start(args.headed ?? false, { signal: extra.signal });
          return textResult("Browser job started");
        }
        if (name === "browser_job_renew") {
          await jobs.renew();
          return textResult("Browser job renewed for one inactivity interval");
        }
        await jobs.finish();
        return textResult("Owned browser job closed");
      }
      // Do not pass the cancellation signal into the inner SDK client: it
      // rejects immediately even while the server operation is still running.
      // Closing our owned context aborts that operation; run tracks its unwind.
      // The inner SDK can also time out or disconnect independently, so its
      // rejected promise must close this job before it can become idle/reusable.
      return await jobs.run(
        async (_owner, { expired }) => {
          const result = await backend.callTool(request.params);
          if (expired)
            result.content = [
              {
                type: "text",
                text: "The previous browser job expired after inactivity; this job has a fresh context.",
              },
              ...(result.content ?? []),
            ];
          return result;
        },
        { signal: extra.signal, closeOnError: true },
      );
    } catch {
      event("skip", { errorClass: "operation" });
      return {
        ...textResult(
          "Managed browser operation failed or was cancelled. Verify the pinned runtime with argus browser install; finish the current job before changing mode.",
        ),
        isError: true,
      };
    }
  });
  return server;
}
