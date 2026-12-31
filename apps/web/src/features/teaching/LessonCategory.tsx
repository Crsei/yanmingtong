import { useState } from 'react';
import { lessonCategories } from './common';

export function normalizeLessonCategory(raw: string) {
  const value = raw.trim();
  return /^[^\p{Cc}]{1,40}$/u.test(value) ? value : '';
}

type Props = {
  extras?:string[];
  value: string;
  onChange: (value: string) => void;
  label?: string;
  placeholder?: string;
  className?: string;
};

export function LessonCategory({ extras=[], value, onChange, label = '课程类别', placeholder = '选择本次实际类别', className = 'biz-field' }: Props) {
  // Keep the untrimmed draft while editing. Only a valid, trimmed label reaches the quote and submission.
  const categories=Array.from(new Set([...extras,...lessonCategories]));
  const [draft, setDraft] = useState(() => value && !categories.includes(value) ? value : undefined);
  const custom = draft !== undefined;
  const error = '类别须为 1–40 个字符，不能包含控制字符。';
  return <>
    <label className={className}>{label}<select name="category" required value={custom ? '自定义' : value} onChange={e => {
      const selected = e.currentTarget.value;
      setDraft(selected === '自定义' ? '' : undefined);
      onChange(selected === '自定义' ? '' : selected);
    }}>
      <option value="" disabled>{placeholder}</option>
      {categories.map(item => <option key={item} value={item}>{item}</option>)}
      <option value="自定义">自定义</option>
    </select></label>
    {custom && <label className={className}>自定义类别<input required value={draft} placeholder="输入类别，最多 40 个字符" onChange={e => {
      const input = e.currentTarget;
      const category = normalizeLessonCategory(input.value);
      input.setCustomValidity(category ? '' : error);
      setDraft(input.value);
      onChange(category);
    }} />{draft && !value && <small role="alert">{error}</small>}</label>}
  </>;
}
