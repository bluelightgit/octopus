import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query';
import { apiClient } from '../client';
import { ChannelType } from './channel';

export const followModelProtocol = -1;

export const channelGrantProtocols = [
    [ChannelType.OpenAIChat, 'OpenAI Chat Completions'],
    [ChannelType.OpenAIResponse, 'OpenAI Responses'],
    [ChannelType.Anthropic, 'Anthropic Messages'],
    [ChannelType.Gemini, 'Gemini'],
    [ChannelType.Volcengine, 'Volcengine'],
    [ChannelType.OpenAIEmbedding, 'OpenAI Embeddings'],
    [6, 'OpenAI Image Generation'],
    [7, 'OpenAI Image Edit'],
    [8, 'OpenAI Audio Transcription'],
    [9, 'OpenAI Realtime WebSocket'],
] as const;

export interface ChannelGrant {
    id: number;
    channel_id: number;
    channel_key_id: number;
    model_name: string;
    outbound_type: number;
    effective_outbound_type?: number;
    channel_name: string;
    key_remark: string;
    available: boolean;
}

export function channelGrantProtocolName(type: number) {
    return channelGrantProtocols.find(([id]) => id === type)?.[1] ?? String(type);
}

export function channelGrantLabel(grant: ChannelGrant) {
    return `${grant.key_remark || `Key #${grant.channel_key_id}`} · ${channelGrantProtocolName(grant.effective_outbound_type ?? grant.outbound_type)}`;
}

export function useChannelGrants() {
    return useQuery({
        queryKey: ['channels', 'grants'],
        queryFn: () => apiClient.get<ChannelGrant[]>('/api/v1/channel/grant/list'),
    });
}

type CreateGrant = Pick<ChannelGrant, 'channel_id' | 'channel_key_id' | 'model_name' | 'outbound_type'>;

export function useCreateChannelGrant() {
    const cache = useQueryClient();
    return useMutation({
        mutationFn: (grant: CreateGrant) => apiClient.post('/api/v1/channel/grant/create', grant),
        onSuccess: () => cache.invalidateQueries({ queryKey: ['channels', 'grants'] }),
    });
}

export function useDeleteChannelGrant() {
    const cache = useQueryClient();
    return useMutation({
        mutationFn: (id: number) => apiClient.delete(`/api/v1/channel/grant/delete/${id}`),
        onSuccess: async () => {
            await Promise.all([
                cache.invalidateQueries({ queryKey: ['channels', 'grants'] }),
                cache.invalidateQueries({ queryKey: ['groups', 'list'] }),
            ]);
        },
    });
}
