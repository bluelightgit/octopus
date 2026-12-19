import { useMemo } from 'react';
import { useModelChannelList, type LLMChannel } from '@/api/endpoints/model';
import { GroupMode } from '@/api/endpoints/group';
import { channelGrantLabel, useChannelGrants } from '@/api/endpoints/channel-grant';

export const MODE_LABELS: Record<GroupMode, string> = {
    [GroupMode.RoundRobin]: 'roundRobin',
    [GroupMode.Random]: 'random',
    [GroupMode.Failover]: 'failover',
    [GroupMode.Weighted]: 'weighted',
    [GroupMode.LeastActive]: 'leastActive',
    [GroupMode.FirstOutput]: 'firstOutput',
    [GroupMode.Throughput]: 'throughput',
    [GroupMode.LowestPrice]: 'lowestPrice',
    [GroupMode.Reliability]: 'reliability',
    [GroupMode.Balanced]: 'balanced',
} as const;

export function normalizeKey(value: string) {
    return value.trim().toLowerCase();
}

export function modelChannelKey(channelId: number, modelName: string, grantId?: number) {
    return grantId ? `grant-${grantId}` : `${channelId}-${modelName}`;
}

export function memberKey(member: Pick<LLMChannel, 'channel_id' | 'name' | 'channel_grant_id'>) {
    return modelChannelKey(member.channel_id, member.name, member.channel_grant_id);
}

export function matchesGroupName(modelName: string, groupKey: string) {
    if (!groupKey) return false;
    return modelName.toLowerCase().includes(groupKey);
}

export function useGroupModelChannels(): LLMChannel[] {
    const { data: models } = useModelChannelList();
    const { data: grants } = useChannelGrants();
    return useMemo(() => [
        ...(models ?? []),
        ...(grants ?? []).map((grant) => ({
            name: grant.model_name,
            enabled: grant.available,
            channel_id: grant.channel_id,
            channel_name: grant.channel_name,
            channel_grant_id: grant.id,
            grant_label: channelGrantLabel(grant),
        })),
    ], [models, grants]);
}


