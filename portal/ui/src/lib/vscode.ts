export type HostOS = 'posix' | 'windows';

const REPO_ROOT_KEY = 'kintsugi_repo_root';
const HOST_OS_KEY = 'kintsugi_host_os';

export function getHostOS(): HostOS {
  const saved = localStorage.getItem(HOST_OS_KEY);
  if (saved === 'posix' || saved === 'windows') return saved;
  return navigator.userAgent.toLowerCase().includes('win') ? 'windows' : 'posix';
}

export function setHostOS(os: HostOS): void {
  localStorage.setItem(HOST_OS_KEY, os);
}

export function getRepoRoot(): string {
  const saved = localStorage.getItem(REPO_ROOT_KEY);
  if (saved) return saved;
  return getHostOS() === 'windows' ? 'C:/Users/dev/kintsugi' : '/home/dev/kintsugi';
}

export function setRepoRoot(rawPath: string, explicitOS?: HostOS): { repoRoot: string; hostOS: HostOS } {
  const trimmed = rawPath.trim();
  let os: HostOS = explicitOS ?? getHostOS();

  if (!explicitOS) {
    if (/^[a-zA-Z]:[\\/]/.test(trimmed)) os = 'windows';
    else if (trimmed.startsWith('/')) os = 'posix';
  }

  localStorage.setItem(REPO_ROOT_KEY, trimmed);
  localStorage.setItem(HOST_OS_KEY, os);
  return { repoRoot: trimmed, hostOS: os };
}

/**
 * Generates clean vscode://file URIs for both POSIX and Windows hosts:
 * - posix ("/home/user/kintsugi", "gitops/apps") -> "vscode://file/home/user/kintsugi/gitops/apps"
 * - windows ("C:/Users/dev/kintsugi", "gitops/apps") -> "vscode://file/C:/Users/dev/kintsugi/gitops/apps"
 */
export function buildVscodeFileUri(
  relativePath = '',
  overrideRoot?: string,
  overrideOS?: HostOS
): string {
  const os = overrideOS ?? getHostOS();
  const root = (overrideRoot ?? getRepoRoot()).trim().replace(/\\/g, '/').replace(/\/+$/, '');
  const rel = relativePath.replace(/\\/g, '/').replace(/^\/+/, '');

  if (os === 'windows') {
    const winRoot = root.replace(/^\/+/, '');
    const fullWin = rel ? `${winRoot}/${rel}` : winRoot;
    return `vscode://file/${fullWin}`;
  }

  const posixRoot = root.startsWith('/') ? root : `/${root}`;
  const fullPosix = rel ? `${posixRoot}/${rel}` : posixRoot;
  return `vscode://file${fullPosix}`;
}

export function buildVscodeTerminalUri(command: string): string {
  return `vscode://concatn8.kintsugi-bridge/terminal?cmd=${encodeURIComponent(command)}`;
}