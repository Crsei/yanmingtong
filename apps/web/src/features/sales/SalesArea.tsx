import { Outlet } from '@tanstack/react-router';
import { useRef, useState, type ReactNode } from 'react';
import { SalesTerms, type LeadReturn } from './model';

export function SalesArea({ children }: { children?: ReactNode }) {
  const [term, setTerm] = useState('');
  const lastLeadLink = useRef<LeadReturn | null>(null);
  return <SalesTerms.Provider value={{ term, setTerm, lastLeadLink }}>{children ?? <Outlet />}</SalesTerms.Provider>;
}
