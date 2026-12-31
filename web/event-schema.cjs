// Orval reads JSON responses. Validate the JSON data of each SSE frame.
module.exports = (spec) => {
  for (const path of Object.values(spec.paths)) {
    const content = path.get?.responses[200]?.content;
    if (content?.["text/event-stream"]) {
      content["application/json"] = content["text/event-stream"];
    }
  }
  // Zod string.max counts UTF-16 units. Match one scalar at a time so the
  // generated validator counts astral characters once, as JSON Schema does.
  const value = spec.components.schemas.HumanValue.properties.value;
  const scalar = String.raw`(?:[^\uD800-\uDFFF]|[\uD800-\uDBFF][\uDC00-\uDFFF])`;
  value.pattern = String.raw`^(?=[\s\S]*${value.pattern})${scalar}{1,${value.maxLength}}(?![\s\S])`;
  delete value.maxLength;
  return spec;
};
