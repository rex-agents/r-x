// Starting a thread (catalog NewThread). Split out of threads.tsx (which re-exports it); stream D
// owns this file.

import { useState } from "react";
import { createThread, useProjects } from "../app/api";
import { Button, Heading, Row, Select, Stack, TextBlock, TextField } from "../ds/components";
import { useSelectedThread } from "./threadList";

export function NewThread({ project: fixedProject }: { project?: string | null }) {
  const projects = useProjects();
  const [, setSel] = useSelectedThread();
  const [project, setProject] = useState<string>(fixedProject ?? "");
  const [prompt, setPrompt] = useState("");
  const [busy, setBusy] = useState(false);
  const [err, setErr] = useState<string>();
  const [done, setDone] = useState<string>();
  const options = (projects.data ?? []).map((p) => ({ id: p.id, label: p.name }));
  const go = async () => {
    if (!prompt.trim() || busy) return;
    setBusy(true); setErr(undefined); setDone(undefined);
    try {
      const r = await createThread({ prompt: prompt.trim(), project: project || undefined });
      setPrompt(""); setDone("Started. It shows up in your thread list in a moment.");
      if (r.id) setSel(r.id);
    } catch (e) { setErr((e as Error).message); }
    finally { setBusy(false); }
  };
  return (
    <Stack gap={3} padding={3}>
      <Heading level={3}>New thread</Heading>
      {!fixedProject && options.length > 0 && (
        <Select label="Project" value={project || options[0].id} onChange={setProject} options={options} />
      )}
      <TextField label="What should the agent do?" multiline value={prompt} onChange={setPrompt} onSubmit={go} placeholder="Describe the task…" errorMessage={err} />
      <Row justify="between">
        <TextBlock size="sm" tone="success">{done}</TextBlock>
        <Button variant="primary" icon="bolt" onPress={go} isDisabled={!prompt.trim() || busy}>{busy ? "Starting…" : "Start thread"}</Button>
      </Row>
    </Stack>
  );
}
