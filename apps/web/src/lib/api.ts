import type { components } from '@yanmingtong/api-client';

export type Problem = components['schemas']['ApiError'];

export class ApiFailure extends Error {
  constructor(readonly status: number, readonly problem: Problem) {
    super(problem.message);
    this.name = 'ApiFailure';
  }
}

export function dataOrThrow<T>(result: { data?: T; error?: Problem; response: Response }): T {
  if (result.error) throw new ApiFailure(result.response.status, result.error);
  if (result.data === undefined || !result.response.ok) throw new Error('服务暂时无法返回数据，请稍后重试。');
  return result.data;
}

export function explain(error: unknown): string {
  return error instanceof ApiFailure ? `${error.message}${error.problem.requestId ? `（请求编号：${error.problem.requestId}）` : ''}` : '暂时无法连接服务，请检查连接后重试。';
}
