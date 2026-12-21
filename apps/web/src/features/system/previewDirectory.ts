import type { components, Session } from '@yanmingtong/api-client';
import { useEffect, useState } from 'react';
import { dataOrThrow } from '../../lib/api';
import { scopedApi } from '../../lib/session';

export type Department = components['schemas']['SystemDepartment'];
export type Target = Department['targets'][number];
export type PreviewInput = components['schemas']['SystemPreviewInput'];

export function usePreviewDirectory(session: Session) {
  const [departments, setDepartments] = useState<Department[]>();
  const [loadError, setLoadError] = useState<unknown>();
  const [revision, refresh] = useState(0);
  useEffect(() => {
    const controller = new AbortController();
    const { signal } = controller;
    async function load() {
      try {
        const result = dataOrThrow(await scopedApi(session).GET('/system/workspace', { signal, cache: 'no-store' }));
        if (!signal.aborted) {
          setLoadError(undefined);
          setDepartments(result);
        }
      } catch (cause) {
        if (!signal.aborted) setLoadError(cause);
      }
    }
    void load();
    return () => controller.abort();
  }, [session, revision]);
  return { departments, loadError, retry: () => { setLoadError(undefined); refresh(n => n + 1); } };
}

export function targetKey(person: Target) {
  return person.studentId ? `student:${person.studentId}` : person.bindingId!;
}

export function currentKey(session: Session) {
  if (session.roleOnly) return '';
  return session.previewStudentId ? `student:${session.previewStudentId}` : session.bindingId;
}

export function previewInput(departmentId: string, role: Session['role'], person?: Target): PreviewInput {
  if (!person) return { departmentId, role };
  return person.studentId ? { departmentId, role, studentId: person.studentId } : { departmentId, role, bindingId: person.bindingId };
}

export function matchesPerson(person: Target, term: string) {
  return person.displayName.toLowerCase().includes(term) || !!person.studentCode?.toLowerCase().includes(term);
}

export function personLabel(person: Target) {
  return [person.displayName, person.studentCode, person.majorName, person.studentId && '未绑定账号'].filter(Boolean).join(' · ');
}
