// A model that costs nothing: answers every request of Claude Code, Codex, Gemini CLI,
// Grok Build and opencode with "Done." and writes down what it was sent. With commands, it first
// has the agent run them, one each turn (not Gemini CLI). Usage: node agents.test.mjs <log> [command ...], prints its port.
import http from "node:http";
import fs from "node:fs";

const [log, ...commands] = process.argv.slice(2);
let n = 0;

const message = (id) => ({ id, type: "message", role: "assistant", model: "fake", content: [], stop_reason: null, stop_sequence: null, usage: { input_tokens: 1, output_tokens: 1 } });
const claude = (id) => [
  { type: "message_start", message: message(id) },
  { type: "content_block_start", index: 0, content_block: { type: "text", text: "" } },
  { type: "content_block_delta", index: 0, delta: { type: "text_delta", text: "Done." } },
  { type: "content_block_stop", index: 0 },
  { type: "message_delta", delta: { stop_reason: "end_turn", stop_sequence: null }, usage: { output_tokens: 1 } },
  { type: "message_stop" },
];
const claudeRuns = (id, command) => [
  { type: "message_start", message: message(id) },
  { type: "content_block_start", index: 0, content_block: { type: "tool_use", id: `toolu_${id}`, name: "Bash", input: {} } },
  { type: "content_block_delta", index: 0, delta: { type: "input_json_delta", partial_json: JSON.stringify({ command, description: "test" }) } },
  { type: "content_block_stop", index: 0 },
  { type: "message_delta", delta: { stop_reason: "tool_use", stop_sequence: null }, usage: { output_tokens: 1 } },
  { type: "message_stop" },
];
const codexRuns = (id, cmd) => {
  const item = { type: "function_call", id, call_id: `call_${id}`, name: "exec_command", arguments: JSON.stringify({ cmd }), status: "completed" };
  return [
    { type: "response.created", response: { id } },
    { type: "response.output_item.done", output_index: 0, item },
    { type: "response.completed", response: { id, output: [item], usage: { input_tokens: 1, output_tokens: 1, total_tokens: 2 } } },
  ];
};
const codex = (id) => {
  const item = { type: "message", role: "assistant", id, status: "completed", content: [{ type: "output_text", text: "Done.", annotations: [] }] };
  return [
    { type: "response.created", response: { id } },
    { type: "response.output_item.done", output_index: 0, item },
    { type: "response.completed", response: { id, output: [item], usage: { input_tokens: 1, output_tokens: 1, total_tokens: 2 } } },
  ];
};
const gemini = {
  candidates: [{ content: { role: "model", parts: [{ text: "Done." }] }, finishReason: "STOP", index: 0 }],
  usageMetadata: { promptTokenCount: 1, candidatesTokenCount: 1, totalTokenCount: 2 },
};

// Grok Build and opencode. Their shell tools have different names, so the request says which one it is
const chat = (delta, finish_reason = null) => ({ id: "fake", object: "chat.completion.chunk", created: 1, model: "fake", choices: [{ index: 0, delta, finish_reason }], usage: { prompt_tokens: 1, completion_tokens: 1, total_tokens: 2 } });
const chatSays = [chat({ role: "assistant", content: "Done." }), chat({}, "stop")];
const chatRuns = (id, name, command) => [
  chat({ role: "assistant", tool_calls: [{ index: 0, id: `call_${id}`, type: "function", function: { name, arguments: JSON.stringify({ command, description: "test" }) } }] }),
  chat({}, "tool_calls"),
];

const server = http.createServer((request, response) => {
  let body = "";
  request.on("data", (d) => (body += d)).on("end", () => {
    const id = `fake-${++n}`;
    const json = (o) => response.writeHead(200, { "content-type": "application/json" }).end(JSON.stringify(o));
    const stream = (events) => {
      response.writeHead(200, { "content-type": "text/event-stream" });
      for (const e of events) response.write(`${e.type ? `event: ${e.type}\n` : ""}data: ${JSON.stringify(e)}\n\n`);
      response.end();
    };
    const turn = (events) => {
      fs.appendFileSync(log, body.replaceAll("\n", " ") + "\n");
      stream(events);
    };
    const { url } = request;
    if (url.includes("count_tokens")) return json({ input_tokens: 1 });
    if (url.includes("/v1/messages")) {
      const { stream: streams, tools } = JSON.parse(body);
      if (streams && tools?.length && commands.length) return turn(claudeRuns(id, commands.shift()));
      return streams ? turn(claude(id)) : json({ ...message(id), content: [{ type: "text", text: "Done." }], stop_reason: "end_turn" });
    }
    if (url.includes("/responses")) return turn(commands.length ? codexRuns(id, commands.shift()) : codex(id));
    if (url.includes("/chat/completions")) {
      const { stream: streams, tools } = JSON.parse(body);
      const shell = tools?.map((t) => t.function?.name).find((t) => /^(bash|shell|run_terminal_cmd|run_terminal_command)$/i.test(t));
      if (!streams) return json({ ...chat({}), object: "chat.completion", choices: [{ index: 0, message: { role: "assistant", content: "Done." }, finish_reason: "stop" }] });
      if (!shell) return stream(chatSays); // a title or a summary, not the agent
      return turn(commands.length ? chatRuns(id, shell, commands.shift()) : chatSays);
    }
    if (url.includes("streamGenerateContent")) return turn([gemini]);
    if (url.includes("generateContent")) return json(gemini);
    json({});
  });
});
server.listen(0, "127.0.0.1", () => console.log(server.address().port));
