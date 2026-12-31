import { useEffect, useState } from "react";
import { Button, Input } from "../../components/Controls";
import { changeSecret, efforts, references, status, update, type Codex, type Profile } from "../project/api";
import s from "../project/Project.module.css";

export function useCodex() {
  const [info, setInfo] = useState<Codex | null>();
  const [attempt, retry] = useState(0);
  // biome-ignore lint/correctness/useExhaustiveDependencies: Manual refresh cancels and restarts polling.
  useEffect(() => {
    const controller = new AbortController();
    const { signal } = controller;
    let timer: number;
    async function check() {
      const result = await status(signal).catch(() => null);
      if (signal.aborted) return;
      setInfo(result);
      timer = window.setTimeout(check, 15000);
    }
    void check();
    return () => { controller.abort(); clearTimeout(timer); };
  }, [attempt]);
  const reason = info === undefined ? "Checking Codex…" : !info ? "Codex status unavailable" :
    info.requiresAuth && !info.authenticated ? "Codex sign-in required" :
    info.state !== "ready" ? "Codex " + info.state :
    !info.models.length ? "No Codex models available" : "";
  return { info, reason, refresh: () => retry(n => n + 1) };
}

export function LocalSettings({ profile, save, codex }: {
  profile?: Profile; save: (p: Profile) => void; codex: ReturnType<typeof useCodex>;
}) {
  const { info, reason, refresh } = codex;
  return <section className={s.page}>
    <h1>{profile ? "Project settings" : "Codex settings"}</h1>
    <div className={s.card}>
      <h2>{reason || "Codex connected"}</h2>
      {info && <p>Account · {info.authenticated ? "Signed in" : info.requiresAuth ? "Sign in required" : "Not required"}</p>}
      {reason && <p>Agent actions are unavailable. Other actions remain available.</p>}
      <Button onClick={refresh}>Refresh status</Button>
    </div>
    {profile ? <>
      <Defaults profile={profile} save={save} models={reason ? [] : info?.models ?? []} />
      <Secrets id={profile.instanceId} />
    </> : <p>Open a project to manage trust, defaults and secrets.</p>}
  </section>;
}

function Defaults({ profile, save, models }: {
  profile: Profile; save: (p: Profile) => void; models: Codex["models"];
}) {
  const [draft, edit] = useState(profile.settings);
  const [busy, wait] = useState(false);
  const [error, report] = useState(false);
  const selected = models.find(m => m.id === draft.model);
  const supported = efforts.filter(e => !e || selected?.efforts.includes(e));
  const invalid = (draft.model && !selected) || !supported.includes(draft.effort);
  async function submit(action: "trust" | "settings") {
    wait(true);
    report(false);
    try {
      const next = await update(profile, action, action === "trust" ? { trusted: !profile.trusted } : draft);
      save(next);
      if (action === "settings") edit(next.settings);
    } catch { report(true); }
    finally { wait(false); }
  }
  return <div className={s.card}>
    <strong>{profile.path}</strong>
    <small>Instance · {profile.instanceId}</small>
    <p>{profile.trusted ? "Trusted" : "Untrusted · Execution disabled. Review the files before allowing commands to run."}</p>
    <Button disabled={busy} onClick={() => submit("trust")}>{profile.trusted ? "Revoke trust" : "Trust this project"}</Button>
    <label>Default model<select disabled={busy} value={draft.model}
      onChange={e => edit({ model: e.target.value, effort: "" })}>
      <option value="">Inherit</option>
      {draft.model && !selected && <option disabled>{draft.model}</option>}
      {models.map(m => <option key={m.id}>{m.id}</option>)}
    </select></label>
    <label>Reasoning effort<select disabled={busy || !selected} value={draft.effort}
      onChange={e => edit({ ...draft, effort: efforts.find(v => v === e.target.value) ?? "" })}>
      {!supported.includes(draft.effort) && <option disabled>{draft.effort}</option>}
      {supported.map(e => <option key={e} value={e}>{e || "Inherit"}</option>)}
    </select></label>
    {invalid && <p role="alert">Model or effort unavailable. Choose compatible defaults.</p>}
    <Button primary disabled={busy || !!invalid || (draft.model === profile.settings.model && draft.effort === profile.settings.effort)}
      onClick={() => submit("settings")}>Save defaults</Button>
    {error && <p role="alert">Could not save project settings. Try again.</p>}
  </div>;
}

function Secrets({ id }: { id: string }) {
  const [names, list] = useState<string[]>();
  const [error, report] = useState("");
  const [busy, wait] = useState(true);
  const [version, reload] = useState(0);
  // biome-ignore lint/correctness/useExhaustiveDependencies: Reload invalidates the previous list after a failed write.
  useEffect(() => {
    const controller = new AbortController();
    const { signal } = controller;
    wait(true);
    list(undefined);
    report("");
    references(id, signal).then(items => {
      if (!signal.aborted) list(items);
    }, () => { if (!signal.aborted) report("Secret references unavailable."); })
      .finally(() => { if (!signal.aborted) wait(false); });
    return () => controller.abort();
  }, [id, version]);
  async function change(name: string, value?: string) {
    wait(true);
    report("");
    try {
      await changeSecret(id, name, value);
      list(old => old && (value === undefined ? old.filter(n => n !== name) : Array.from(new Set([...old, name]))));
    } catch { report("Could not update secret. Check the name and keychain."); }
    finally { wait(false); }
  }
  return <div className={s.card}>
    <h2>Secret references</h2>
    {names?.map(name => <div key={name} className={s.actions}><code>{name}</code>
      <Button disabled={busy} onClick={() => {
        if (window.confirm("Remove " + name + "?")) void change(name);
      }}>Remove {name}</Button></div>)}
    {names && <form className={s.form} autoComplete="off" onSubmit={e => {
      e.preventDefault();
      const data = new FormData(e.currentTarget);
      e.currentTarget.reset();
      void change(String(data.get("name")), String(data.get("value")));
    }}>
      <Input label="Reference name" name="name" required disabled={busy} />
      <Input label="New secret value" name="value" type="password" autoComplete="new-password" required disabled={busy} />
      <Button type="submit" disabled={busy}>Save secret</Button>
    </form>}
    {error && <div role="alert">{error} <Button onClick={() => reload(version + 1)}>Reload references</Button></div>}
  </div>;
}
