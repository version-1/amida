// Orval reads JSON responses. Validate the JSON data of each SSE frame.
module.exports = (spec) => {
  for (const path of Object.values(spec.paths)) {
    const content = path.get?.responses[200]?.content;
    if (content?.["text/event-stream"]) {
      content["application/json"] = content["text/event-stream"];
    }
  }
  return spec;
};
