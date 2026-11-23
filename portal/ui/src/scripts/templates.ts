// portal/ui/src/scripts/templates.ts
import { bindSharedShellEvents, fetchOverview, type OverviewResponse } from '../lib/api';
import { html, setHtml } from '../lib/html';
import { buildVscodeFileUri } from '../lib/vscode';

let state: OverviewResponse | null = null;

const GOLDEN_PATH_TEMPLATES = [
  {
    name: 'Kubernetes Web Service Base',
    category: 'gitops-app',
    path: 'gitops/apps/bases',
    description: 'Non-root Deployment, ClusterIP Service, HTTPRoute, and Kustomization base.',
  },
  {
    name: 'Cluster Infrastructure Add-Ons',
    category: 'gitops-infra',
    path: 'gitops/infrastructure/bases',
    description: 'Gateway API, External Secrets Operator, and observability collector bases.',
  },
  {
    name: 'Terraform Cloud Foundation Modules',
    category: 'terraform',
    path: 'infra/modules',
    description: 'Reusable VPC networking, managed Kubernetes, database, and secrets-bridge modules.',
  },
];

function render(): void {
  const list = document.getElementById('template-catalog-list');
  if (!list) return;

  setHtml(
    list,
    GOLDEN_PATH_TEMPLATES.map(
      (tpl) => html`
        <div class="card" style="padding: 1rem;">
          <div class="section-heading">
            <span>${tpl.name}</span>
            <span class="badge">${tpl.category}</span>
          </div>
          <p class="muted" style="margin: 0.35rem 0 0.75rem;">${tpl.description}</p>
          <div class="btn-row" style="justify-content: space-between; align-items: center;">
            <code>${tpl.path}</code>
            <a href="${buildVscodeFileUri(tpl.path)}" class="btn-ceramic">Open in VSCode ↗</a>
          </div>
        </div>
      `
    )
  );
}

bindSharedShellEvents(() => state, render);
fetchOverview().then((data) => {
  state = data;
  render();
});