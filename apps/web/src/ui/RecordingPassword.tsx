import { useState } from 'react';
import { dataOrThrow, explain } from '../lib/api';
import { useWorkspace } from '../lib/workspace';

// Fetch only on request. Never put the password in a URL or shared query cache.
export function RecordingPassword({ lessonId }: { lessonId: string }) {
  const { api, session } = useWorkspace();
  const [password, setPassword] = useState('');
  const [pending, setPending] = useState(false);
  const [error, setError] = useState('');
  if (session.systemPreview || session.previewAdminBindingId) return null;
  async function toggle() {
    if (password) { setPassword(''); return; }
    setError('');
    setPending(true);
    try {
      setPassword(dataOrThrow(await api.GET('/teaching/lessons/{id}/proof-password', { params: { path: { id: lessonId } } })));
    } catch (cause) {
      setError(explain(cause));
    } finally {
      setPending(false);
    }
  }
  return <div>
    <button className="text-action" type="button" disabled={pending} aria-expanded={!!password} onClick={toggle}>{password ? '隐藏录屏密码' : '查看录屏密码'}</button>
    {password && <code style={{ overflowWrap: 'anywhere', whiteSpace: 'pre-wrap', userSelect: 'all' }}>{password}</code>}
    {error && <small role="alert">{error}</small>}
  </div>;
}
