import * as Dialog from '@radix-ui/react-dialog';
import { useQuery } from '@tanstack/react-query';
import { useEffect, useRef, useState } from 'react';
import { dataOrThrow } from '../../lib/api';
import { roleLabel } from '../../lib/roles';
import { switchWorkIdentity } from '../../lib/session';
import { useWorkspace } from '../../lib/workspace';
import { Failure, Loading } from '../../ui/Feedback';
import './WorkIdentitySwitcher.css';

const controls = 'input, textarea, select, form button[aria-pressed]';
type FieldValue = string | boolean | null | undefined;
function valueOf(field: Element): FieldValue {
  if (field instanceof HTMLInputElement) {
    if (field.type === 'radio' || field.type === 'checkbox') return field.checked;
    if (field.type === 'password' || field.type === 'file') return undefined;
    return field.value;
  }
  if (field instanceof HTMLTextAreaElement || field instanceof HTMLSelectElement) return field.value;
  return field.getAttribute('aria-pressed');
}

function hasDraft(edited: WeakMap<Element, FieldValue>) {
  for (const field of document.querySelectorAll(controls)) {
    if (!edited.has(field)) continue;
    const original = edited.get(field);
    if (original === undefined || original !== valueOf(field)) return true;
  }
  return false;
}

// Ask live workspace tabs on demand, so closing an editor or tab never leaves
// a stale dirty flag. Only a one-use question ID and a yes/no signal cross tabs.
function askOtherTabs(channel: BroadcastChannel) {
  const check = crypto.randomUUID();
  return new Promise<boolean>(resolve => {
    const timer = window.setTimeout(() => finish(false), 250);
    function receive({ data }: MessageEvent) {
      if (data?.dirty === check) finish(true);
    }
    function finish(dirty: boolean) {
      window.clearTimeout(timer);
      channel.removeEventListener('message', receive);
      resolve(dirty);
    }
    channel.addEventListener('message', receive);
    channel.postMessage({ check });
  });
}

// Capture before React updates controlled fields. The switcher stays mounted with
// the workspace; weak keys let closed editors and previous routes drop their drafts.
function useDraftCheck() {
  const [edited] = useState(() => new WeakMap<Element, FieldValue>());
  const peers = useRef<BroadcastChannel | null>(null);
  useEffect(() => {
    const initial = new WeakMap<Element, FieldValue>();
    function capture(event: Event) {
      if (!(event.target instanceof Element)) return;
      const field = event.type === 'click' ? event.target.closest('form button[aria-pressed]') : event.target;
      if (!field?.matches(controls) || field.closest('[role="search"]')) return;
      if (event.type === 'focusin') initial.set(field, valueOf(field));
      else if (!edited.has(field)) edited.set(field, event.type === 'click' ? valueOf(field) : initial.get(field));
    }
    function reset(event: Event) {
      if (event.target instanceof HTMLFormElement) event.target.querySelectorAll(controls).forEach(field => edited.delete(field));
    }
    // Document capture includes native dialogs and editors portaled outside main.
    const events = ['focusin', 'input', 'change', 'click'];
    for (const name of events) document.addEventListener(name, capture, true);
    document.addEventListener('reset', reset, true);
    if (typeof BroadcastChannel !== 'undefined') {
      const channel = new BroadcastChannel('yanmingtong:work-drafts');
      peers.current = channel;
      channel.onmessage = ({ data }) => {
        if (typeof data?.check === 'string' && hasDraft(edited)) channel.postMessage({ dirty: data.check });
      };
    }
    return () => {
      peers.current?.close();
      peers.current = null;
      for (const name of events) document.removeEventListener(name, capture, true);
      document.removeEventListener('reset', reset, true);
    };
  }, [edited]);
  return () => hasDraft(edited) || (peers.current && askOtherTabs(peers.current));
}

function IdentityChoices({ choose }: { choose: (id: string) => void }) {
  const { api, session } = useWorkspace();
  const query = useQuery({
    queryKey: ['portal', 'work-identities', session.bindingId], networkMode: 'always',
    queryFn: async ({ signal }) => dataOrThrow(await api.GET('/me/work-identities', { signal, cache: 'no-store' })),
  });
  // The portal query policy refetches on mount. Never offer stale choices while
  // the latest permissions are being checked, including after a failed refresh.
  if (query.isFetching || !query.isFetchedAfterMount || query.isPending) return <Loading>正在核对工作身份…</Loading>;
  if (query.isError) return <Failure error={query.error} retry={() => void query.refetch()} />;
  return <div className="work-identity-list">
    {query.data.map(identity => {
      const current = identity.id === session.bindingId;
      return <button key={identity.id} type="button" disabled={current} aria-current={current || undefined}
        onClick={() => choose(identity.id)}>
        <span className="work-identity-heading">
          <strong>{identity.departmentName}（{identity.departmentCode}） · {roleLabel(identity.role)}</strong>
          <span>{current ? '当前身份' : '切换'}</span>
        </span>
        {(identity.majorName || identity.majorCode) && <span className="work-identity-major">专业：{identity.majorName}{identity.majorCode && `（${identity.majorCode}）`}</span>}
        <span className="work-identity-counts">
          <span>{identity.pendingLabel} <strong>{identity.pendingCount ?? '暂不可用'}</strong></span>
          <span>未读通知 <strong>{identity.unreadCount}</strong></span>
        </span>
      </button>;
    })}
    {!query.data.some(identity => identity.id !== session.bindingId) && <p role="status">暂无其他可切换的工作身份。</p>}
  </div>;
}

export default function WorkIdentitySwitcher() {
  const { session } = useWorkspace();
  const checkDrafts = useDraftCheck();
  const trigger = useRef<HTMLButtonElement>(null);
  const [open, setOpen] = useState(false);
  const [pending, setPending] = useState(false);
  const [error, setError] = useState<unknown>();
  const switching = useRef(false);
  const role = roleLabel(session.role);
  const major = session.majorName || session.majorCode;
  const title = `${session.departmentName} · ${role}${major ? ` · ${major}` : ''}`;

  async function choose(id: string) {
    if (switching.current || id === session.bindingId) return;
    switching.current = true;
    setPending(true);
    try {
      const dirty = await checkDrafts();
      if (!trigger.current) return;
      if (dirty && !window.confirm('当前或其他标签页有未保存的修改。切换工作身份后，本浏览器的所有标签页都会返回新工作台。确定放弃修改并切换吗？')) {
        switching.current = false;
        setPending(false);
        setOpen(false);
        return;
      }
      await switchWorkIdentity(id);
    } catch (cause) { switching.current = false; setPending(false); setError(cause); }
  }

  return <Dialog.Root open={open} onOpenChange={next => {
    if (!switching.current) { setOpen(next); setError(undefined); }
  }}>
    <Dialog.Trigger ref={trigger} className="work-identity-trigger" title={title} aria-label={`切换工作身份，当前：${title}`}>
      <span className="work-identity-summary"><strong>{session.departmentName}</strong><span>{role}{major && ` · ${major}`}</span></span>
      <span className="work-identity-action">
        <svg aria-hidden="true" width="16" height="16" viewBox="0 0 16 16" fill="none" stroke="currentColor" strokeWidth="1.4" strokeLinecap="round" strokeLinejoin="round"><path d="M2 5h12l-3-3M14 11H2l3 3" /></svg>
        切换
      </span>
    </Dialog.Trigger>
    <Dialog.Portal container={document.getElementById('workspace-overlays')}>
      <Dialog.Overlay className="work-identity-overlay" />
      <Dialog.Content className="work-identity-dialog">
        <div className="panel-heading"><Dialog.Title>切换工作身份</Dialog.Title><Dialog.Close disabled={pending} className="text-action">关闭</Dialog.Close></div>
        <Dialog.Description>选择身份后，本浏览器的所有标签页都会返回新工作台。请先保存修改。</Dialog.Description>
        {pending ? <Loading>正在切换工作身份…</Loading> : error != null ? <Failure error={error} retry={() => setError(undefined)} />
          : <IdentityChoices choose={choose} />}
      </Dialog.Content>
    </Dialog.Portal>
  </Dialog.Root>;
}
