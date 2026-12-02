'use client';

import { GroupProtocolFamily, GroupProtocolRoutingMode, GroupRouteAffinityMode, type GroupItem } from '@/api/endpoints/group';
import {
    MorphingDialogClose,
    MorphingDialogTitle,
    MorphingDialogDescription,
    useMorphingDialog,
} from '@/components/ui/morphing-dialog';
import { useCreateGroup } from '@/api/endpoints/group';
import { useTranslations } from 'next-intl';
import { GroupEditor } from './Editor';
import { toast } from '@/components/common/Toast';

export function CreateDialogContent() {
    const { setIsOpen } = useMorphingDialog();
    const createGroup = useCreateGroup();
    const t = useTranslations('group');

    return (
        <div className="w-screen max-w-full md:max-w-4xl h-[calc(100vh-2rem)] min-h-0 flex flex-col">
            <MorphingDialogTitle className="shrink-0">
                <header className="mb-5 flex items-center justify-between">
                    <h2 className="text-2xl font-bold text-card-foreground">
                        {t('create.title')}
                    </h2>
                    <MorphingDialogClose
                        className="relative right-0 top-0"
                        variants={{
                            initial: { opacity: 0, scale: 0.8 },
                            animate: { opacity: 1, scale: 1 },
                            exit: { opacity: 0, scale: 0.8 },
                        }}
                    />
                </header>
            </MorphingDialogTitle>
            <MorphingDialogDescription className="flex-1 min-h-0 overflow-hidden">
                <GroupEditor
                    submitText={t('create.submit')}
                    submittingText={t('create.submitting')}
                    isSubmitting={createGroup.isPending}
                    onSubmit={({ name, match_regex, mode, first_token_time_out, session_keep_time, preferred_protocol_family, protocol_routing_mode, route_affinity_mode, responses_websocket_enabled, members }) => {
                        const items: GroupItem[] = members.map((member, index) => ({
                            channel_id: member.channel_id,
                            model_name: member.name,
                            channel_grant_id: member.channel_grant_id,
                            priority: index + 1,
                            weight: member.weight ?? 1,
                        }));

                        createGroup.mutate(
                            { name, mode, match_regex: match_regex ?? '', first_token_time_out: first_token_time_out ?? 0, session_keep_time: session_keep_time ?? 0, preferred_protocol_family: preferred_protocol_family ?? GroupProtocolFamily.Auto, protocol_routing_mode: protocol_routing_mode ?? GroupProtocolRoutingMode.PreferSameProtocol, route_affinity_mode: route_affinity_mode ?? GroupRouteAffinityMode.Auto, responses_websocket_enabled: responses_websocket_enabled ?? false, items },
                            {
                                onSuccess: () => setIsOpen(false),
                                onError: (error) => toast.error(t('toast.createFailed'), { description: error.message }),
                            }
                        );
                    }}
                />
            </MorphingDialogDescription>
        </div>
    );
}
