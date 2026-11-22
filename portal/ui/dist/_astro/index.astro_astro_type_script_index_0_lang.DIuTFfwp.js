var e=null,t=localStorage.getItem(`kintsugi_repo_root`)||`/Users/dev/kintsugi`;async function n(){let t=await fetch(`/api/v1/overview`);t.status===401?window.location.href=`/login`:(e=await t.json(),r())}function r(){if(!e)return;let r=e,a=document.getElementById(`env-filter`).value;document.getElementById(`operator-badge`).textContent=`${r.operator.email} (${r.operator.role})`,document.getElementById(`stat-clusters`).textContent=r.summary.clustersHealthy,document.getElementById(`stat-gitops`).textContent=r.summary.gitopsStatus,document.getElementById(`stat-alerts`).textContent=String(r.summary.activeAlerts),document.getElementById(`stat-spend`).textContent=`$${r.summary.monthlySpendUsd}/mo`;let o=document.getElementById(`grafana-global-link`);o.href=`${r.grafanaBaseUrl}/explore`;let s=r.clusters.filter(e=>a===`all`||e.environment===a),c=document.getElementById(`cluster-tbody`);c.innerHTML=s.map(e=>{let n=`vscode://file/${t.replace(/\/$/,``)}/${e.overlayPath}`,i=`${r.grafanaBaseUrl}/d/k8s-cluster?var-cluster=${encodeURIComponent(e.name)}`,a=e.status===`healthy`?`pill-ok`:`pill-sleep`;return`
        <tr>
          <td><strong>${e.name}</strong></td>
          <td>${e.environment}</td>
          <td>${e.k8sVersion}</td>
          <td>${e.nodes}</td>
          <td><code>${e.gitRevision}</code></td>
          <td><span class="pill ${a}">${e.status}</span></td>
          <td class="btn-row">
            <button type="button" data-connect="${e.name}">Connect CLI</button>
            <a href="${n}"><button type="button">VSCode</button></a>
            <a href="${i}" target="_blank" rel="noreferrer"><button type="button">Grafana ↗</button></a>
          </td>
        </tr>
      `}).join(``),c.querySelectorAll(`button[data-connect]`).forEach(e=>{e.addEventListener(`click`,()=>{let t=r.clusters.find(t=>t.name===e.dataset.connect);t&&i(t)})});let l=document.getElementById(`configs-tbody`);l.innerHTML=r.configs.filter(e=>a===`all`||e.environment===a).map(e=>`<tr><td><code>${e.key}</code></td><td>${e.environment}</td><td>${e.value}</td></tr>`).join(``);let u=document.getElementById(`secrets-tbody`);u.innerHTML=r.secrets.map(e=>`
      <tr>
        <td><code>${e.key}</code></td>
        <td class="muted">${e.vaultPath}</td>
        <td><span class="pill pill-ok">${e.esoStatus}</span></td>
        <td><button type="button" data-rotate="${e.key}">Rotate</button></td>
      </tr>
    `).join(``),u.querySelectorAll(`button[data-rotate]`).forEach(e=>{e.addEventListener(`click`,async()=>{let t=e.dataset.rotate,r=prompt(`Enter new secret value for ${t} (write-only; never stored in browser):`);r&&(await fetch(`/api/v1/secrets/rotate`,{method:`POST`,headers:{"Content-Type":`application/json`},body:JSON.stringify({key:t,value:r})})).ok&&await n()})});let d=document.getElementById(`audit-tbody`);d.innerHTML=r.auditLogs.map(e=>`
      <tr>
        <td class="muted">${new Date(e.createdAt).toLocaleString()}</td>
        <td>${e.actorEmail}</td>
        <td><code>${e.action}</code></td>
        <td><code>${e.target}</code></td>
        <td>${e.environment}</td>
      </tr>
    `).join(``);let f=document.getElementById(`docker-daemon-status`);f&&r.dockerWatch&&(f.textContent=r.dockerWatch.daemonStatus);let p=document.getElementById(`watched-containers-tbody`);p&&r.dockerWatch&&(p.innerHTML=r.dockerWatch.containers.map(e=>`
        <tr>
            <td><strong>${e.name}</strong></td>
            <td>${e.tier}</td>
            <td><code>${e.image}</code></td>
            <td><span class="pill ${e.state===`running`?`pill-ok`:`pill-sleep`}">${e.state}</span></td>
            <td class="muted">${e.status}</td>
            <td><button type="button" data-logs="${e.logsCommand}">Logs CLI</button></td>
        </tr>
        `).join(``))}function i(e){let t=document.getElementById(`connect-panel`);document.getElementById(`connect-title`).textContent=`Connect to ${e.name}`,document.getElementById(`connect-prereq`).textContent=e.connectPrereq,document.getElementById(`connect-snippet`).textContent=e.connectCommand;let n=document.getElementById(`terminal-uri-btn`);n.href=`warp://action/new_tab?command=${encodeURIComponent(e.connectCommand)}`,t.style.display=`block`}document.getElementById(`env-filter`)?.addEventListener(`change`,r),document.getElementById(`close-connect`)?.addEventListener(`click`,()=>{document.getElementById(`connect-panel`).style.display=`none`}),document.getElementById(`copy-snippet-btn`)?.addEventListener(`click`,async()=>{let e=document.getElementById(`connect-snippet`)?.textContent||``;await navigator.clipboard.writeText(e),alert(`Copied CLI snippet to clipboard`)}),document.getElementById(`vscode-root-btn`)?.addEventListener(`click`,()=>{let e=prompt(`Enter local path to your kintsugi repository:`,t);e&&(t=e,localStorage.setItem(`kintsugi_repo_root`,e),r())}),document.getElementById(`logout-btn`)?.addEventListener(`click`,async()=>{await fetch(`/api/v1/auth/logout`,{method:`POST`}),window.location.href=`/login`}),n();