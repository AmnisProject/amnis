import { withMermaid } from 'vitepress-plugin-mermaid';

export default withMermaid({
  title: 'Amnis',
  description: 'Policy-Based VPN Routing, DNS Micro-Proxy & AmneziaWG 3.1+ Engine for Keenetic Routers',
  base: '/amnis/',
  cleanUrls: true,
  lastUpdated: false,
  srcExclude: ['session_state.md', 'session_log.md', 'decisions-archive.md'],

  head: [
    ['link', { rel: 'icon', type: 'image/svg+xml', href: '/amnis/logo-mark.svg' }],
    ['meta', { name: 'theme-color', content: '#0e0f12', media: '(prefers-color-scheme: dark)' }],
    ['meta', { name: 'theme-color', content: '#f6f5f2', media: '(prefers-color-scheme: light)' }],
    ['meta', { property: 'og:type', content: 'website' }],
    ['meta', { property: 'og:title', content: 'Amnis — Policy-Based AmneziaWG 3.1+ Engine for Keenetic' }],
    ['meta', { property: 'og:description', content: 'Single-binary Go daemon (~18 MB VmRSS) with DNS micro-proxy, Netlink IPSets, per-device MAC policies, and an opt-in 72 KB Svelte 5 WebUI.' }],
    ['meta', { name: 'twitter:card', content: 'summary_large_image' }],
  ],

  themeConfig: {
    logo: { light: '/logo-mark-light.svg', dark: '/logo-mark.svg' },
    siteTitle: 'AMNIS',

    nav: [
      { text: 'Quick Start', link: '/how-to/installation-and-setup' },
      { text: 'Architecture', link: '/explanation/amnis-architecture' },
      { text: 'CLI & Config', link: '/reference/cli-and-config-spec' },
      { text: 'Hardware', link: '/research/hardware-profiles' },
      { text: 'Roadmap', link: '/roadmap' },
    ],

    sidebar: [
      {
        text: 'How-To Guides',
        collapsed: false,
        items: [
          { text: 'Installation & Setup', link: '/how-to/installation-and-setup' },
          { text: 'Development & CI/CD', link: '/how-to/amnis-development-pipeline' },
          { text: 'Hardware Validation', link: '/how-to/hardware-validation-pipeline' },
        ],
      },
      {
        text: 'Explanation',
        collapsed: false,
        items: [
          { text: 'Amnis Architecture', link: '/explanation/amnis-architecture' },
          { text: 'Ironclad PBR Orchestration', link: '/explanation/ironclad-pbr-orchestration' },
          { text: 'ULM Manifesto', link: '/explanation/ulm-manifesto' },
        ],
      },
      {
        text: 'Reference',
        collapsed: true,
        items: [
          { text: 'CLI & Configuration', link: '/reference/cli-and-config-spec' },
          { text: 'Engineering Standards', link: '/reference/engineering-standards' },
          { text: 'Ironclad DNS Core', link: '/reference/ironclad-dns-core-spec' },
          { text: 'Keenetic RCI Spec', link: '/reference/keenetic-rci-ultimate-spec' },
          { text: 'MIPS Compatibility', link: '/reference/mips-compatibility-standard' },
          { text: 'Logging Standard', link: '/reference/logging-standard' },
          { text: 'AST Guard & Ingestion', link: '/reference/ast-guard-and-ingestion' },
          { text: 'ULM Input Formats', link: '/reference/ulm-input-formats' },
          { text: 'Testbench Config', link: '/reference/testbench-config-spec' },
        ],
      },
      {
        text: 'Platform Research',
        collapsed: true,
        items: [
          { text: 'Hardware Profiles', link: '/research/hardware-profiles' },
          { text: 'TSPU & AWG 3.1+ Analysis', link: '/research/tspu-and-awg31-analysis' },
          { text: 'MIPS Stabilization Chronicle', link: '/research/mips-stabilization-chronicle' },
          { text: 'PPE / HWNAT / WED Offload', link: '/research/hardware-acceleration-ppe-wed' },
          { text: 'IPSet Netlink Realization', link: '/research/ipset-netlink-realization' },
        ],
      },
      {
        text: 'Project',
        items: [
          { text: 'Roadmap', link: '/roadmap' },
        ],
      },
    ],

    socialLinks: [
      { icon: 'github', link: 'https://github.com/AmnisProject/amnis' },
    ],

    search: {
      provider: 'local',
    },

    footer: {
      message: 'Released under the MIT License.',
      copyright: 'Amnis Project — Keenetic AmneziaWG 3.1+ Orchestrator',
    },
  },
});
