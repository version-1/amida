# Artifact

An Artifact is an immutable result managed by Amida. Nodes exchange references that include an ID. The Artifact Store saves and retrieves the content.

## From creation to reuse

1. A video generation Node registers the video it created in its [Workspace](workspace.md) as Artifact A.
2. A subtitling Node retrieves A, adds subtitles in its Workspace, and registers the result as a new Artifact B.
3. A thumbnail generation Node can still reference the original A.

Once registered, the content stays unchanged. A modified result gets a new ID even if the filename stays the same.

## References and history

Artifact references share a common JSON Schema object definition. The ID that users specify is independent of the physical storage location.

Metadata records the name, media type, size, storage location, originating Node Run, and IDs of the input Artifacts. This lets you trace B back to the original video A and the run that processed it.

Lifecycle management handles retention and deletion. Caching of task results requires explicit opt-in.
