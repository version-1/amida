#!/usr/bin/env node
const fs = require("node:fs");
const path = require("node:path");
const readline = require("node:readline");

if (process.argv[2] !== "app-server") process.exit(2);
const send = (message) => console.log(JSON.stringify(message));
const threadId = "review-thread";
const turnId = "write-turn";
readline.createInterface({ input: process.stdin }).on("line", (line) => {
  const { id, method, params } = JSON.parse(line);
  const reply = (result) => send({ id, result });
  switch (method) {
    case "initialize":
      return reply({ userAgent: "local" });
    case "initialized":
      return;
    case "account/read":
      return reply({ requiresOpenaiAuth: false });
    case "model/list":
      return reply({ data: [{ model: "local", supportedReasoningEfforts: [{ reasoningEffort: "low" }] }] });
    case "thread/start":
      return reply({ thread: { id: threadId }, model: "local", reasoningEffort: "low" });
    case "turn/start":
      fs.appendFileSync(path.join(process.env.HOME, "turns"), "start\n");
      fs.writeFileSync(path.join(params.cwd, "report.txt"), "local report");
      reply({ turn: { id: turnId } });
      send({ method: "item/completed", params: {
        threadId, turnId, item: { type: "agentMessage", text: JSON.stringify({ verdict: "ok" }) },
      } });
      return send({ method: "turn/completed", params: {
        threadId, turn: { id: turnId, status: "completed", items: [] },
      } });
    default:
      throw new Error(method);
  }
});
