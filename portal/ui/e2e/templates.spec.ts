import { expect, test, type APIRequestContext, type Page } from '@playwright/test';
import { signIn, watchForErrors } from './helpers';

const unique = (prefix: string) => `${prefix}-${Math.random().toString(36).slice(2, 8)}`;

async function starterId(api: APIRequestContext, slug: string): Promise<string> {
  const res = await api.get('/api/v1/template-blocks');
  const { blocks } = await res.json();
  const block = blocks.find((b: { slug: string; status: string }) => b.slug === slug && b.status === 'published');
  expect(block, `starter block ${slug}`).toBeTruthy();
  return block.id;
}

/** Creates and publishes a web-service template through the API (as admin). */
async function publishWebService(page: Page): Promise<{ id: string; name: string }> {
  const api = page.request;
  const name = unique('Web service');
  const create = await api.post('/api/v1/templates', {
    data: {
      slug: unique('web-service'),
      name,
      description: 'Deployment, probes and Service',
      parametersSchema: {
        properties: {
          app: { type: 'string', title: 'App name', pattern: '^[a-z][a-z0-9-]*$' },
          image: { type: 'string', title: 'Image' },
          replicas: { type: 'integer', title: 'Replicas', default: 2, minimum: 1, maximum: 10 },
        },
        required: ['app', 'image'],
      },
      composition: {
        files: [
          {
            path: 'gitops/apps/{{% .app %}}/deployment.yaml',
            format: 'k8s-yaml',
            blocks: [
              { block: await starterId(api, 'k8s-deployment'), bind: { name: '{{% .app %}}', image: '{{% .image %}}', replicas: '{{% .replicas %}}' } },
              { block: await starterId(api, 'k8s-probes') },
            ],
          },
          {
            path: 'gitops/apps/{{% .app %}}/service.yaml',
            format: 'k8s-yaml',
            blocks: [{ block: await starterId(api, 'k8s-service'), bind: { name: '{{% .app %}}' } }],
          },
        ],
      },
      exampleValues: { app: 'demo', image: 'ghcr.io/acme/demo:1.0.0' },
    },
  });
  expect(create.status(), await create.text()).toBe(201);
  const { id } = await create.json();
  expect((await api.post(`/api/v1/templates/${id}/submit`)).ok()).toBeTruthy();
  const publish = await api.post(`/api/v1/templates/${id}/publish`);
  expect(publish.ok(), await publish.text()).toBeTruthy();
  return { id, name };
}

test('library lists templates and starter blocks', async ({ page }) => {
  const noErrors = watchForErrors(page);
  await signIn(page);
  const { name } = await publishWebService(page);
  await page.goto('/templates');
  await expect(page.locator('#templates-tbody')).toContainText(name);
  await expect(page.locator('#blocks-tbody')).toContainText('Deployment (non-root)');

  await page.selectOption('#block-category', 'terraform');
  await expect(page.locator('#blocks-tbody')).toContainText('S3 bucket');
  await expect(page.locator('#blocks-tbody')).not.toContainText('Deployment (non-root)');
  await page.fill('#block-search', 'vpc');
  await expect(page.locator('#blocks-tbody tr')).toHaveCount(1);
  await page.screenshot({ path: 'test-results/screens/templates-library.png', fullPage: true });
  noErrors();
});

test('use a template: form, live preview and policy', async ({ page }) => {
  const noErrors = watchForErrors(page);
  await signIn(page);
  const { id, name } = await publishWebService(page);
  await page.goto('/templates');
  await page.locator('#templates-tbody tr', { hasText: name }).getByRole('link', { name: 'Use' }).click();
  await expect(page).toHaveURL(new RegExp(`/templates/use\\?id=${id}`));

  // Example values give an immediate preview.
  await expect(page.locator('#file-tabs button')).toHaveCount(2);
  await expect(page.locator('#file-path')).toHaveText('gitops/apps/demo/deployment.yaml');
  await expect(page.locator('#preview-editor')).toContainText('kind: Deployment');
  await expect(page.locator('#policy-panel')).toContainText('passing');

  // Typing updates the preview.
  await page.fill('#param-app', 'payments-api');
  await page.fill('#param-replicas', '4');
  await expect(page.locator('#file-path')).toHaveText('gitops/apps/payments-api/deployment.yaml');
  await expect(page.locator('#preview-editor')).toContainText('replicas: 4');

  // Invalid input is reported next to the field.
  await page.fill('#param-app', 'Payments API');
  await expect(page.locator('[data-param-error="app"]')).toContainText('must match');
  await page.fill('#param-app', 'payments-api');
  await expect(page.locator('[data-param-error="app"]')).toBeHidden();

  await page.locator('#file-tabs button', { hasText: 'service.yaml' }).click();
  await expect(page.locator('#preview-editor')).toContainText('kind: Service');
  await page.screenshot({ path: 'test-results/screens/templates-use.png', fullPage: true });
  noErrors();
});
