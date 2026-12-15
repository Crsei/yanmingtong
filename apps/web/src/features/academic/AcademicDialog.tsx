import { useEffect, useId, useRef, type ReactNode } from 'react';

export function AcademicDialog({ title, children, close, pending, wide, drawer }: {
  title: string; children: ReactNode; close: () => void; pending: boolean; wide?: boolean; drawer?: boolean;
}) {
  const dialog = useRef<HTMLDialogElement>(null);
  const label = useId();
  useEffect(() => {
    const element = dialog.current!;
    element.showModal();
    return () => element.close();
  }, []);
  return <dialog ref={dialog} className="academic-dialog" data-wide={wide} data-drawer={drawer} aria-labelledby={label}
    onCancel={event => { event.preventDefault(); if (!pending) close(); }}>
    <div className="panel-heading"><h2 id={label}>{title}</h2>
      <button type="button" className="text-action" aria-label="关闭编辑窗口" disabled={pending} onClick={close}>×</button>
    </div>
    {children}
  </dialog>;
}
