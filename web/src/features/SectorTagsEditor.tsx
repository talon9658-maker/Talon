import { useEffect, useState, type FormEvent } from 'react';
import { request } from '../../shared/api/market';

type Tags = { revision: number; tags: string[] };

export function SectorTagsEditor({ assetID }: { assetID: string }) {
  const [open, setOpen] = useState(false);
  const [editor, setEditor] = useState<{ data: Tags; draft: string }>();
  const [revision, setRevision] = useState(0);
  const [saving, setSaving] = useState(false);
  const [saved, setSaved] = useState(false);
  const [error, setError] = useState('');
  const path = `/sector-tags/${encodeURIComponent(assetID)}`;
  useEffect(() => {
    if (!open) return;
    const controller = new AbortController();
    void request<Tags>(path, { signal: AbortSignal.any([controller.signal, AbortSignal.timeout(5000)]) }).then(
      (data) => { if (!controller.signal.aborted) setEditor({ data, draft: data.tags.join('、') }); },
      (failure: Error) => { if (!controller.signal.aborted) setError(failure.message); },
    );
    return () => controller.abort();
  }, [path, open, revision]);

  const reload = () => { setEditor(undefined); setSaved(false); setError(''); setRevision((value) => value + 1); };

  async function save(event: FormEvent) {
    event.preventDefault();
    if (!editor || saving) return;
    setSaving(true);
    setError('');
    setSaved(false);
    try {
      const tags = editor.draft.split(/[,，、]/).map((tag) => tag.trim()).filter(Boolean);
      const data = await request<Tags>(path, {
        method: 'PUT', headers: { 'Content-Type': 'application/json' }, body: JSON.stringify({ revision: editor.data.revision, tags }), signal: AbortSignal.timeout(5000),
      });
      setEditor({ data, draft: data.tags.join('、') });
      setSaved(true);
    } catch (failure) {
      setError(failure instanceof Error ? failure.message : '无法保存板块标签');
    } finally { setSaving(false); }
  }

  return <details className="news-context" onToggle={(event) => {
    if (event.target !== event.currentTarget) return;
    if (event.currentTarget.open && !saving) reload();
    setOpen(event.currentTarget.open);
  }}>
    <summary>维护板块标签</summary>
    {open && <>
      <p className="detail-note">同一资产的现货与永续共享标签。最多 8 个，用逗号或顿号分隔；留空保存可清除。新标签从保存时起生效，不回改历史。</p>
      {error && <p role="alert" className="detail-error">{error} <button type="button" className="local-action" onClick={reload}>重新读取</button></p>}
      {!editor && !error && <p role="status">正在读取板块标签</p>}
      {editor && <form className="detail-toolbar" onSubmit={(event) => void save(event)}>
        <label>板块标签 <input value={editor.draft} maxLength={300} disabled={saving} onChange={(event) => { setSaved(false); setEditor({ ...editor, draft: event.target.value }); }} /></label>
        <button className="local-action" type="submit" disabled={saving}>{saving ? '保存中' : '保存标签'}</button>
      </form>}
      {saved && <p role="status">板块标签已保存，后续扫描采用新标签。</p>}
    </>}
  </details>;
}
