import { roleLabel } from '../../lib/roles';
import type { Role } from './catalog';
import './preview.css';

const icons: Record<Role, string> = {
  director: 'Contact5', academic: 'Contact3', advisor: 'Students', teacher: 'Assignments',
  finance: 'Statements', sales: 'Contact', blogger: 'Messages', student: 'Dossier',
  editor: 'Verification', guest: 'Library',
};
export const previewRoles = Object.keys(icons) as Role[];

interface Props {
  role: Role;
  displayName?: string;
  current?: boolean;
  disabled: boolean;
  onClick: () => void;
}

export default function PreviewRole({ role, displayName, current, disabled, onClick }: Props) {
  return <h2><button type="button" className="preview-role" disabled={disabled} onClick={onClick}>
    <span className="preview-icon"><img src={`/workspace/${icons[role]}.svg`} alt="" width="19" height="19" /></span>
    <span>{roleLabel(role)}{displayName && <small>{displayName}</small>}</span>
    {current && <em>当前</em>}
    <span className="preview-go">进入工作台 <span aria-hidden="true">→</span></span>
  </button></h2>;
}
