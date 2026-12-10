### Added

- **Demo: the public demo site.** A build of the UI with `PUBLIC_KINTSUGI_DEMO=true` answers the
  API in the browser from `kintsugi-demo`'s recordings: a banner with a role switcher (viewer,
  operator, admin), template and block versions through their whole review kept in the tab with
  their audit log entries, dashboard cards and the container view kept too, and template
  previews and policy dry-runs answered for the values the pages start with. Users, tokens,
  settings, scans and policy changes say they aren't available in the demo. A normal build
  doesn't include any of it. CI publishes the demo to GitHub Pages (kintsugi-demo.concatn8.com)
  when a release is tagged.
- **`kintsugi-demo -check DIR`** fails on anything in a built demo that looks real: an email
  outside the example domains, an IP address outside the documentation and private ranges, or a
  URL to a host not on a short list.
