import { create } from "@bufbuild/protobuf";
import { createClient, type Transport } from "@connectrpc/connect";

import { GetRelationshipsResponseSchema, GraphService, type GetRelationshipsResponse } from "@/gen/twitterlike/graph/v1/graph_pb";

/** GetRelationships 一次最多查詢的人數（見 contract）。 */
export const MAX_BATCH = 100;

type Waiter = { resolve: (r: GetRelationshipsResponse) => void; reject: (e: unknown) => void };

/**
 * 把同一輪渲染中各元件分別要的追蹤關係合併成一個 GetRelationships 請求（超過上限時分批）。
 * 使用者列表每一列都有追蹤按鈕，各自查詢時一頁 20 人就是 20 個請求。
 *
 * 每個使用者仍各自得到只含他一筆的 GetRelationshipsResponse，與逐一查詢時的快取內容相同。
 */
export class RelationshipLoader {
  private pending = new Map<bigint, Waiter[]>();
  private scheduled = false;
  private client;

  constructor(transport: Transport) {
    this.client = createClient(GraphService, transport);
  }

  load(userId: bigint): Promise<GetRelationshipsResponse> {
    return new Promise((resolve, reject) => {
      const waiters = this.pending.get(userId);
      if (waiters) waiters.push({ resolve, reject });
      else this.pending.set(userId, [{ resolve, reject }]);
      if (!this.scheduled) {
        this.scheduled = true;
        // 等同一輪渲染的元件都登記完（各查詢在 commit 時依序開始）
        setTimeout(() => this.flush(), 0);
      }
    });
  }

  private flush() {
    const batch = this.pending;
    this.pending = new Map();
    this.scheduled = false;
    const ids = [...batch.keys()];
    for (let i = 0; i < ids.length; i += MAX_BATCH) void this.fetch(ids.slice(i, i + MAX_BATCH), batch);
  }

  private async fetch(ids: bigint[], batch: Map<bigint, Waiter[]>) {
    try {
      const res = await this.client.getRelationships({ userIds: ids });
      const byId = new Map(res.relationships.map((r) => [r.userId, r]));
      for (const id of ids) {
        const r = byId.get(id);
        for (const w of batch.get(id)!) {
          if (r) w.resolve(create(GetRelationshipsResponseSchema, { relationships: [r] }));
          else w.reject(new Error(`GetRelationships: no relationship for user ${id}`));
        }
      }
    } catch (err) {
      for (const id of ids) for (const w of batch.get(id)!) w.reject(err);
    }
  }
}

const loaders = new WeakMap<Transport, RelationshipLoader>();

/** 每個 transport 共用一個 loader。 */
export function relationshipLoader(transport: Transport): RelationshipLoader {
  let l = loaders.get(transport);
  if (!l) {
    l = new RelationshipLoader(transport);
    loaders.set(transport, l);
  }
  return l;
}
