import type { Meta, StoryObj } from '@storybook/react-vite';
import { useState } from 'react';
import { ApiFailure } from '../src/lib/api';
import { Empty, Failure, Loading } from '../src/ui/Feedback';

const meta = { title: '基础组件/状态反馈', decorators: [Story => <main className="standalone"><Story /></main>] } satisfies Meta;
export default meta;
type Story = StoryObj<typeof meta>;

export const Pending: Story = { name: '加载中', render: () => <Loading>正在读取通知…</Loading> };
export const NoMessages: Story = { name: '空收件箱', render: () => <Empty title="暂无消息">有新的业务进展时，通知会出现在这里。</Empty> };
export const Denied: Story = { name: '身份受限', render: () => <Failure error={new ApiFailure(403, {
  code: 'forbidden', message: '当前身份无权访问此内容。', requestId: 'isolated-component-example',
})} /> };
function RetryExample() {
  const [attempts, setAttempts] = useState(0);
  return <><Failure error={new TypeError('network')} retry={() => setAttempts(n => n + 1)} /><p role="status">样例重试次数：{attempts}</p></>;
}
export const Retry: Story = { name: '失败与键盘重试', render: () => <RetryExample /> };
