import { useLayoutEffect, useRef, type ReactNode } from 'react';

export function DossierDialog({ title, drawer, busy, children, onDismiss }: {
  title: string; drawer?: boolean; busy?: boolean; children: ReactNode; onDismiss: () => void;
}) {
  const ref = useRef<HTMLDialogElement>(null);
  useLayoutEffect(() => {
    const dialog = ref.current!;
    dialog.showModal();
    return () => dialog.close();
  }, []);
  return <dialog ref={ref} className="dossier-dialog" data-drawer={drawer} aria-label={title} onCancel={e => {
    e.preventDefault();
    if (!busy) onDismiss();
  }}>
    <div className="panel-heading"><h2>{title}</h2>
      <button type="button" className="text-action" disabled={busy} onClick={onDismiss}>关闭</button>
    </div>
    {children}
  </dialog>;
}
