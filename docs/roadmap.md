# Roadmap

What's being built in Kintsugi, and what comes after. What works today is in the [README's status table](../README.md#at-a-glance).

## Next

- **Templates write into your repository**, through the VSCode bridge ([design](design/template-builder.md)).
- **Several secret stores at once**, with rotation started through the store and approved by a second person ([decision 004](decisions/004-kintsugi-reads-several-secret-stores-and-rotates-only-through-the-store.md)).
- **Templates kept in Git**, reviewed on GitHub or GitLab, with drafts in Kintsugi ([decision 007](decisions/007-templates-live-in-a-git-repository-and-kintsugi-is-an-overlay-on-it.md)).
- **Projects**: repositories, pipelines, containers and the rest linked by the product they belong to, with a page for each ([decision 008](decisions/008-a-project-file-and-labels-link-everything-kintsugi-shows.md)).

## Later

- **The Clusters page on live data** instead of samples.
- **Cost estimates on pull requests.**

## Not in scope

Kintsugi reads and operates on infrastructure; it doesn't provide it. Reference infrastructure (Terraform modules, cloud environments, and the Kubernetes layer that Flux keeps in sync) is in [infra-nexus](https://github.com/ccn8-caleb/infra-nexus). What the portal needs from the platform it runs on is in [platform requirements](platform-requirements.md).
