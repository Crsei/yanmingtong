import type { components } from '@yanmingtong/api-client';

export const weeklyRiskLabels: Record<components['schemas']['WeeklyRiskLevel'], string> = {
  none: '无风险', low: '低风险', medium: '中风险', high: '高风险', unrated: '历史记录未分级，待核实',
};
export const reportableRiskLevels = ['none', 'low', 'medium', 'high'] as const;
export function isReportableRiskLevel(value: string): value is typeof reportableRiskLevels[number] {
  return reportableRiskLevels.some(level => level === value);
}
