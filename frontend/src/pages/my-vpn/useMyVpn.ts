import { useQuery, useQueryClient } from '@tanstack/react-query';

import { keys } from '@/api/queryKeys';
import { MyVpnProfileSchema, type MyVpnProfile } from '@/schemas/myVpn';
import { HttpUtil } from '@/utils';
import { parseMsg } from '@/utils/zodValidate';

const JSON_BODY = {
  headers: { 'Content-Type': 'application/json' },
  silentSuccess: true,
};

async function fetchProfile(): Promise<MyVpnProfile> {
  const msg = await HttpUtil.get('/me/api/profile', undefined, {
    silent: true,
  });
  const profile = msg.success ? parseMsg(msg, MyVpnProfileSchema, 'me/profile').obj : null;
  if (!profile) throw new Error(msg.msg || 'Failed to load the profile');
  return profile;
}

export interface RemovedDevice {
  last: boolean;
  newOnNextVisit: boolean;
}

export function useMyVpn() {
  const queryClient = useQueryClient();
  const queryKey = keys.me.profile();
  // Reading the profile gives a person without devices a new one, so only a visit may read it.
  const query = useQuery({
    queryKey,
    queryFn: fetchProfile,
    staleTime: 0,
    refetchOnWindowFocus: false,
    refetchOnReconnect: false,
  });

  async function addDevice(name: string): Promise<number | null> {
    const msg = await HttpUtil.post<{ id: number }>('/me/api/devices', { name }, JSON_BODY);
    if (!msg.success || !msg.obj) return null;
    await query.refetch();
    return msg.obj.id;
  }

  async function renameDevice(id: number, name: string): Promise<boolean> {
    const msg = await HttpUtil.post(`/me/api/devices/${id}/rename`, { name }, JSON_BODY);
    if (msg.success) await query.refetch();
    return msg.success;
  }

  async function removeDevice(id: number): Promise<RemovedDevice | null> {
    const msg = await HttpUtil.post<{
      remaining: number;
      newOnNextVisit: boolean;
    }>(`/me/api/devices/${id}/remove`, {}, JSON_BODY);
    if (!msg.success || !msg.obj) return null;
    const last = !msg.obj.remaining;
    if (last) {
      queryClient.setQueryData<MyVpnProfile>(
        queryKey,
        (old) =>
          old && {
            ...old,
            devices: [],
            addBlocked: old.deviceLimit > 0 ? '' : old.addBlocked,
          },
      );
    } else {
      await query.refetch();
    }
    return { last, newOnNextVisit: msg.obj.newOnNextVisit };
  }

  return { ...query, addDevice, renameDevice, removeDevice };
}
