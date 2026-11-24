import { setHtml, type SafeHtml } from './html';
import {
  buildVscodeFileUri,
  getHostOS,
  getRepoRoot,
  setRepoRoot,
  type HostOS,
} from './vscode';

export function getModalElements() {
  const dialog = document.getElementById('kintsugi-modal') as HTMLDialogElement | null;
  const form = document.getElementById('modal-form') as HTMLFormElement | null;
  const titleEl = document.getElementById('modal-title');
  const descEl = document.getElementById('modal-desc');
  const fieldsEl = document.getElementById('modal-fields');
  const submitBtn = document.getElementById('modal-submit-btn') as HTMLButtonElement | null;
  const cancelBtn = document.getElementById('modal-cancel-btn') as HTMLButtonElement | null;
  const closeXBtn = document.getElementById('modal-cancel-x') as HTMLButtonElement | null;

  if (!dialog || !form || !titleEl || !descEl || !fieldsEl || !submitBtn || !cancelBtn || !closeXBtn) {
    throw new Error('Missing #kintsugi-modal elements in DOM');
  }

  return { dialog, form, titleEl, descEl, fieldsEl, submitBtn, cancelBtn, closeXBtn };
}

/**
 * Opens the Local Repository Path + Host OS modal with a live vscode://file URI preview.
 */
export function openRepoSettingsModal(): Promise<boolean> {
  const { dialog, form, titleEl, descEl, fieldsEl, submitBtn, cancelBtn, closeXBtn } = getModalElements();

  titleEl.textContent = 'Local Repository & Host OS';
  descEl.textContent = 'Configure where your Kintsugi repository lives so VSCode links match your local filesystem.';
  submitBtn.textContent = 'Save Path Settings';

  const currentOS = getHostOS();
  const currentRoot = getRepoRoot();

  fieldsEl.innerHTML = `
    <label class="field">
      <span class="muted">Local Host Operating System</span>
      <select id="modal-host-os">
        <option value="posix" ${currentOS === 'posix' ? 'selected' : ''}>Linux / macOS (POSIX — /home/...)</option>
        <option value="windows" ${currentOS === 'windows' ? 'selected' : ''}>Windows (Drive Letter — C:/...)</option>
      </select>
    </label>

    <label class="field">
      <span class="muted">Local Repository Root Path</span>
      <input
        type="text"
        id="modal-repo-path"
        class="mono"
        spellcheck="false"
        required
      />
    </label>

    <div class="field">
      <span class="muted">Generated VSCode URI Preview</span>
      <code id="modal-uri-preview" class="uri-preview-box"></code>
    </div>
  `;

  const osInput = document.getElementById('modal-host-os') as HTMLSelectElement;
  const pathInput = document.getElementById('modal-repo-path') as HTMLInputElement;
  const previewEl = document.getElementById('modal-uri-preview') as HTMLElement;

  pathInput.value = currentRoot;

  const updatePreview = () => {
    const selectedOS: HostOS = osInput.value === 'windows' ? 'windows' : 'posix';
    previewEl.textContent = buildVscodeFileUri(
      'gitops/clusters/prod/kustomization.yaml',
      pathInput.value || (selectedOS === 'windows' ? 'C:/Users/dev/kintsugi' : '/home/dev/kintsugi'),
      selectedOS
    );
  };

  updatePreview();

  pathInput.addEventListener('input', () => {
    const val = pathInput.value.trim();
    if (/^[a-zA-Z]:[\\/]/.test(val)) osInput.value = 'windows';
    else if (val.startsWith('/')) osInput.value = 'posix';
    updatePreview();
  });

  osInput.addEventListener('change', updatePreview);

  return new Promise((resolve) => {
    const cleanup = (saved: boolean) => {
      fieldsEl.innerHTML = '';
      form.onsubmit = null;
      cancelBtn.onclick = null;
      closeXBtn.onclick = null;
      dialog.oncancel = null;
      if (dialog.open) dialog.close();
      resolve(saved);
    };

    cancelBtn.onclick = () => cleanup(false);
    closeXBtn.onclick = () => cleanup(false);
    dialog.oncancel = (e) => {
      e.preventDefault();
      cleanup(false);
    };

    form.onsubmit = (e) => {
      e.preventDefault();
      const raw = pathInput.value.trim();
      if (!raw) return;
      const chosenOS: HostOS = osInput.value === 'windows' ? 'windows' : 'posix';
      setRepoRoot(raw, chosenOS);
      window.dispatchEvent(new CustomEvent('kintsugi:repo-settings-changed'));
      cleanup(true);
    };

    dialog.showModal();
    pathInput.focus();
    pathInput.select();
  });
}

/**
 * Opens a masked, write-only secret rotation modal and wipes the input from DOM on close.
 */
export function openSecretRotateModal(secretKey: string, vaultPath: string): Promise<string | null> {
  const { dialog, form, titleEl, descEl, fieldsEl, submitBtn, cancelBtn, closeXBtn } = getModalElements();

  titleEl.textContent = `Rotate Secret — ${secretKey}`;
  descEl.textContent = `Target: ${vaultPath}. Write-only submission; value is wiped from memory immediately after dispatch.`;
  submitBtn.textContent = 'Rotate Secret';

  fieldsEl.innerHTML = `
    <label class="field">
      <span class="muted">New Secret Value</span>
      <div class="inline-row">
        <input
          type="password"
          id="modal-secret-value"
          autocomplete="new-password"
          spellcheck="false"
          placeholder="Enter new credential value..."
          class="mono grow"
          required
        />
        <button type="button" id="modal-toggle-secret" class="btn-ceramic btn-subtle">Show</button>
      </div>
    </label>
  `;

  const secretInput = document.getElementById('modal-secret-value') as HTMLInputElement;
  const toggleBtn = document.getElementById('modal-toggle-secret') as HTMLButtonElement;

  toggleBtn.addEventListener('click', () => {
    const isHidden = secretInput.type === 'password';
    secretInput.type = isHidden ? 'text' : 'password';
    toggleBtn.textContent = isHidden ? 'Hide' : 'Show';
  });

  return new Promise((resolve) => {
    const cleanup = (value: string | null) => {
      // Zero out input and remove nodes so secret never persists in DOM
      secretInput.value = '';
      fieldsEl.innerHTML = '';
      form.onsubmit = null;
      cancelBtn.onclick = null;
      closeXBtn.onclick = null;
      dialog.oncancel = null;
      if (dialog.open) dialog.close();
      resolve(value);
    };

    cancelBtn.onclick = () => cleanup(null);
    closeXBtn.onclick = () => cleanup(null);
    dialog.oncancel = (e) => {
      e.preventDefault();
      cleanup(null);
    };

    form.onsubmit = (e) => {
      e.preventDefault();
      const val = secretInput.value;
      if (!val) return;
      cleanup(val);
    };

    dialog.showModal();
    secretInput.focus();
  });
}

/**
 * Asks the user to confirm a sensitive action. When requireCode is true the
 * user must enter a current authenticator code. Resolves to the code ('' when
 * no code is required), or null if cancelled.
 */
export function openConfirmModal(opts: {
  title: string;
  description: string;
  confirmLabel: string;
  requireCode: boolean;
  /** Irreversible action: the submit button is styled as destructive. */
  danger?: boolean;
}): Promise<string | null> {
  const { dialog, form, titleEl, descEl, fieldsEl, submitBtn, cancelBtn, closeXBtn } = getModalElements();

  titleEl.textContent = opts.title;
  descEl.textContent = opts.description;
  submitBtn.textContent = opts.confirmLabel;
  submitBtn.classList.toggle('btn-subtle', Boolean(opts.danger));
  submitBtn.classList.toggle('btn-danger', Boolean(opts.danger));
  fieldsEl.innerHTML = opts.requireCode
    ? `
      <label class="field">
        <span class="muted">Your authenticator code</span>
        <input type="text" id="modal-confirm-code" class="mono" inputmode="numeric"
          autocomplete="one-time-code" pattern="[0-9]{6}" maxlength="6" placeholder="123456" required />
      </label>
    `
    : '';
  const codeInput = document.getElementById('modal-confirm-code') as HTMLInputElement | null;

  return new Promise((resolve) => {
    const cleanup = (value: string | null) => {
      fieldsEl.innerHTML = '';
      submitBtn.classList.remove('btn-subtle', 'btn-danger');
      form.onsubmit = null;
      cancelBtn.onclick = null;
      closeXBtn.onclick = null;
      dialog.oncancel = null;
      if (dialog.open) dialog.close();
      resolve(value);
    };

    cancelBtn.onclick = () => cleanup(null);
    closeXBtn.onclick = () => cleanup(null);
    dialog.oncancel = (e) => {
      e.preventDefault();
      cleanup(null);
    };
    form.onsubmit = (e) => {
      e.preventDefault();
      cleanup(codeInput ? codeInput.value.trim() : '');
    };

    dialog.showModal();
    (codeInput ?? submitBtn).focus();
  });
}

export interface InfoModal {
  /** Replaces the body, e.g. when fresh data arrives while the modal is open. */
  update(body: SafeHtml): void;
  close(): void;
  /** Resolves once the modal is closed (by the user or close()). */
  closed: Promise<void>;
}

/**
 * Shows read-only content in the wide modal with a single Close button.
 * The body is escaped HTML from the html`` template tag.
 */
export function openInfoModal(opts: { title: string; description: string; body: SafeHtml }): InfoModal {
  const { dialog, form, titleEl, descEl, fieldsEl, submitBtn, cancelBtn, closeXBtn } = getModalElements();

  titleEl.textContent = opts.title;
  descEl.textContent = opts.description;
  submitBtn.textContent = 'Close';
  cancelBtn.style.display = 'none';
  form.classList.add('wide');
  setHtml(fieldsEl, opts.body);

  let resolveClosed!: () => void;
  const closed = new Promise<void>((resolve) => (resolveClosed = resolve));
  let open = true;
  const close = () => {
    if (!open) return;
    open = false;
    fieldsEl.innerHTML = '';
    cancelBtn.style.display = '';
    form.classList.remove('wide');
    form.onsubmit = null;
    closeXBtn.onclick = null;
    dialog.oncancel = null;
    if (dialog.open) dialog.close();
    resolveClosed();
  };
  closeXBtn.onclick = close;
  dialog.oncancel = (e) => {
    e.preventDefault();
    close();
  };
  form.onsubmit = (e) => {
    e.preventDefault();
    close();
  };

  dialog.showModal();
  // Focus the top close button so long content opens scrolled to the top.
  form.scrollTop = 0;
  closeXBtn.focus();
  return {
    update: (body) => {
      if (open) setHtml(fieldsEl, body);
    },
    close,
    closed,
  };
}

/** Shows a one-time link (e.g. an invitation) with a copy button. */
export function openLinkModal(opts: { title: string; description: string; link: string }): Promise<void> {
  const { dialog, form, titleEl, descEl, fieldsEl, submitBtn, cancelBtn, closeXBtn } = getModalElements();

  titleEl.textContent = opts.title;
  descEl.textContent = opts.description;
  submitBtn.textContent = 'Done';
  cancelBtn.style.display = 'none';
  fieldsEl.innerHTML = `
    <div class="inline-row">
      <input type="text" id="modal-link" class="mono grow" readonly />
      <button type="button" id="modal-copy-link" class="btn-ceramic">Copy</button>
    </div>
  `;
  const linkInput = document.getElementById('modal-link') as HTMLInputElement;
  const copyBtn = document.getElementById('modal-copy-link') as HTMLButtonElement;
  linkInput.value = opts.link;
  copyBtn.addEventListener('click', async () => {
    await navigator.clipboard.writeText(opts.link);
    copyBtn.textContent = '✓ Copied';
  });

  return new Promise((resolve) => {
    const cleanup = () => {
      linkInput.value = '';
      fieldsEl.innerHTML = '';
      cancelBtn.style.display = '';
      form.onsubmit = null;
      closeXBtn.onclick = null;
      dialog.oncancel = null;
      if (dialog.open) dialog.close();
      resolve();
    };
    closeXBtn.onclick = cleanup;
    dialog.oncancel = (e) => {
      e.preventDefault();
      cleanup();
    };
    form.onsubmit = (e) => {
      e.preventDefault();
      cleanup();
    };

    dialog.showModal();
    linkInput.select();
  });
}
/** Asks for a line of text (e.g. a review note). Resolves to the text, or null if cancelled. */
export function openTextModal(opts: { title: string; description: string; label: string; confirmLabel: string }): Promise<string | null> {
  const { dialog, form, titleEl, descEl, fieldsEl, submitBtn, cancelBtn, closeXBtn } = getModalElements();

  titleEl.textContent = opts.title;
  descEl.textContent = opts.description;
  submitBtn.textContent = opts.confirmLabel;
  fieldsEl.innerHTML = `
    <label class="field">
      <span class="muted" id="modal-text-label"></span>
      <textarea id="modal-text" rows="4" required></textarea>
    </label>
  `;
  (document.getElementById('modal-text-label') as HTMLElement).textContent = opts.label;
  const input = document.getElementById('modal-text') as HTMLTextAreaElement;

  return new Promise((resolve) => {
    const cleanup = (value: string | null) => {
      fieldsEl.innerHTML = '';
      form.onsubmit = null;
      cancelBtn.onclick = null;
      closeXBtn.onclick = null;
      dialog.oncancel = null;
      if (dialog.open) dialog.close();
      resolve(value);
    };
    cancelBtn.onclick = () => cleanup(null);
    closeXBtn.onclick = () => cleanup(null);
    dialog.oncancel = (e) => {
      e.preventDefault();
      cleanup(null);
    };
    form.onsubmit = (e) => {
      e.preventDefault();
      const text = input.value.trim();
      if (text) cleanup(text);
    };
    dialog.showModal();
    input.focus();
  });
}
