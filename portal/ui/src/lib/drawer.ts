// The command drawer at the top of every page: shows a CLI command to copy or
// run in VSCode. Markup lives in ControlTowerLayout.astro.
import { buildVscodeTerminalUri } from './vscode';

/** Alternative commands the user can switch between (containers: logs/stats/inspect). */
export type CommandModes = Record<'logs' | 'stats' | 'inspect', string>;

let activeCommand = '';

const byId = <T extends HTMLElement = HTMLElement>(id: string) => document.getElementById(id) as T | null;

function setCommand(command: string): void {
  activeCommand = command;
  byId('connect-snippet')!.textContent = command;
}

export function showCommandDrawer(opts: {
  title: string;
  detail: string;
  command: string;
  modes?: CommandModes;
}): void {
  const panel = byId('connect-panel');
  if (!panel) return;

  byId('connect-title')!.textContent = opts.title;
  byId('connect-prereq')!.textContent = opts.detail;
  setCommand(opts.command);

  const modeBar = byId('container-cmd-modes');
  if (modeBar) {
    modeBar.hidden = !opts.modes;
    const buttons = modeBar.querySelectorAll<HTMLButtonElement>('button[data-cmd-mode]');
    buttons.forEach((btn) => {
      const command = opts.modes?.[btn.dataset.cmdMode as keyof CommandModes];
      btn.classList.toggle('btn-subtle', command !== opts.command);
      btn.onclick = command
        ? () => {
            setCommand(command);
            buttons.forEach((b) => b.classList.toggle('btn-subtle', b !== btn));
          }
        : null;
    });
  }

  panel.hidden = false;
  panel.scrollIntoView({ behavior: 'smooth', block: 'nearest' });
}

/** Wires the drawer's Close / Copy / Run in VSCode buttons. Called once by the shell. */
export function bindCommandDrawer(): void {
  byId('close-connect')?.addEventListener('click', () => {
    byId('connect-panel')!.hidden = true;
  });

  byId<HTMLButtonElement>('copy-snippet-btn')?.addEventListener('click', async (e) => {
    const btn = e.currentTarget as HTMLButtonElement;
    if (!activeCommand) return;
    await navigator.clipboard.writeText(activeCommand);
    const original = btn.textContent;
    btn.textContent = '✓ Copied';
    setTimeout(() => {
      btn.textContent = original;
    }, 1500);
  });

  byId('vscode-terminal-btn')?.addEventListener('click', () => {
    if (activeCommand) window.location.href = buildVscodeTerminalUri(activeCommand);
  });
}
