import type { Session } from '@yanmingtong/api-client';

type Role = Session['role'];

// Labels only. An entry here never grants a route, data or another identity.
const labels = {
  academic: '教务', advisor: '学管', teacher: '课任老师', finance: '财务',
  director: '部门负责人', sales: '销售', blogger: '博主', student: '学生',
  editor: '内容审核', guest: '游客',
} satisfies Record<Role, string>;

export function roleLabel(role: Role) { return labels[role]; }
