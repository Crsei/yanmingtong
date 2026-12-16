import { dataOrThrow } from '../../lib/api';
import { useWorkspace } from '../../lib/workspace';
import { Reader } from './Reader';

export function ProtectedReader({id,readLabel='阅读完整内容',downloadLabel='下载内容附件'}: {id:string;readLabel?:string;downloadLabel?:string}) {
  const { api, session } = useWorkspace();
  return <Reader key={id} readLabel={readLabel} downloadLabel={downloadLabel}
    read={async signal => dataOrThrow(await api.GET('/resources/{id}/content', {params:{path:{id}}, signal, cache:'no-store'}))}
    attachment={session.systemPreview ? undefined : async signal => dataOrThrow(await api.GET('/resources/{id}/attachment', {params:{path:{id}}, signal, cache:'no-store'}))} />;
}
