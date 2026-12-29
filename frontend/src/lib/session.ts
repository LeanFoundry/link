export const MY_VPN_PATH = '/my-vpn';

// The server sets false for people without panel access; it enforces the same rule on every API call.
export function isAdmin(): boolean {
  return window.X_UI_IS_ADMIN !== false;
}
