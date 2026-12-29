import { Navigate, Outlet, useLocation } from 'react-router';

import { useWebSocketBridge } from '@/api/websocketBridge';
import { usePageTitle } from '@/hooks/usePageTitle';
import CommandPalette from '@/components/command-palette/CommandPalette';
import { isAdmin, MY_VPN_PATH } from '@/lib/session';

function AdminLayout() {
  useWebSocketBridge();
  return (
    <>
      <Outlet />
      <CommandPalette />
    </>
  );
}

function UserLayout() {
  const { pathname } = useLocation();
  return pathname === MY_VPN_PATH ? <Outlet /> : <Navigate to={MY_VPN_PATH} replace />;
}

export default function PanelLayout() {
  usePageTitle();
  return isAdmin() ? <AdminLayout /> : <UserLayout />;
}
