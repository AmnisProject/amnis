import { withMermaid } from 'vitepress-plugin-mermaid';

const enSidebar = [
  {
    text: 'How-To Guides',
    collapsed: false,
    items: [
      { text: 'Keenetic: Entware Setup (USB & Flash)', link: '/how-to/entware-setup' },
      { text: 'Keenetic: Installation & Setup', link: '/how-to/installation-and-setup' },
      { text: 'OpenWrt: Installation & Setup (fw4)', link: '/how-to/openwrt-setup' },
      { text: 'Development & CI/CD', link: '/how-to/amnis-development-pipeline' },
      { text: 'Hardware Validation (Keenetic)', link: '/how-to/hardware-validation-pipeline' },
      { text: 'OpenWrt PVE Validation Lab', link: '/how-to/openwrt-pve-validation-lab' },
    ],
  },
  {
    text: 'Explanation',
    collapsed: false,
    items: [
      { text: 'Amnis Architecture', link: '/explanation/amnis-architecture' },
      { text: 'Ironclad PBR Orchestration', link: '/explanation/ironclad-pbr-orchestration' },
      { text: 'ULM Manifesto', link: '/explanation/ulm-manifesto' },
      { text: 'ADR-0001: OpenWrt Monorepo Target', link: '/adr/0001-openwrt-monorepo-target' },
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
];

const ruSidebar = [
  {
    text: 'Руководства (How-To)',
    collapsed: false,
    items: [
      { text: 'Keenetic: Установка Entware', link: '/ru/how-to/entware-setup' },
      { text: 'Keenetic: Установка и настройка', link: '/ru/how-to/installation-and-setup' },
      { text: 'OpenWrt: Установка и настройка (fw4)', link: '/ru/how-to/openwrt-setup' },
      { text: 'CI/CD и разработка (EN)', link: '/how-to/amnis-development-pipeline' },
      { text: 'Валидация на Keenetic (EN)', link: '/how-to/hardware-validation-pipeline' },
      { text: 'Стенд OpenWrt на PVE (EN)', link: '/how-to/openwrt-pve-validation-lab' },
    ],
  },
  {
    text: 'Архитектура',
    collapsed: false,
    items: [
      { text: 'Архитектура Amnis', link: '/ru/explanation/amnis-architecture' },
      { text: 'Оркестрация PBR (EN)', link: '/explanation/ironclad-pbr-orchestration' },
      { text: 'Манифест ULM (EN)', link: '/explanation/ulm-manifesto' },
      { text: 'ADR-0001: Цель OpenWrt (EN)', link: '/adr/0001-openwrt-monorepo-target' },
    ],
  },
  {
    text: 'Справочник',
    collapsed: false,
    items: [
      { text: 'Команды CLI и amnis.json', link: '/ru/reference/cli-and-config-spec' },
      { text: 'Ядро DNS (EN)', link: '/reference/ironclad-dns-core-spec' },
      { text: 'Спецификация RCI (EN)', link: '/reference/keenetic-rci-ultimate-spec' },
      { text: 'Стандарт MIPS (EN)', link: '/reference/mips-compatibility-standard' },
      { text: 'Стандарты инженерии (EN)', link: '/reference/engineering-standards' },
      { text: 'Форматы списков ULM (EN)', link: '/reference/ulm-input-formats' },
    ],
  },
  {
    text: 'Исследования (EN)',
    collapsed: true,
    items: [
      { text: 'Профили железа (EN)', link: '/research/hardware-profiles' },
      { text: 'Анализ ТСПУ и AWG 3.1+ (EN)', link: '/research/tspu-and-awg31-analysis' },
      { text: 'Хроника MIPS (EN)', link: '/research/mips-stabilization-chronicle' },
      { text: 'Аппаратный offload PPE/WED (EN)', link: '/research/hardware-acceleration-ppe-wed' },
      { text: 'IPSet Netlink (EN)', link: '/research/ipset-netlink-realization' },
    ],
  },
  {
    text: 'Проект',
    items: [
      { text: 'Дорожная карта', link: '/ru/roadmap' },
    ],
  },
];

export default withMermaid({
  title: 'Amnis',
  base: '/amnis/',
  cleanUrls: true,
  lastUpdated: false,
  srcExclude: ['session_state.md', 'session_log.md', 'decisions-archive.md'],

  head: [
    ['link', { rel: 'icon', type: 'image/svg+xml', href: '/amnis/logo-mark.svg' }],
    ['meta', { name: 'theme-color', content: '#0e0f12', media: '(prefers-color-scheme: dark)' }],
    ['meta', { name: 'theme-color', content: '#f6f5f2', media: '(prefers-color-scheme: light)' }],
    ['meta', { property: 'og:type', content: 'website' }],
    ['meta', { property: 'og:title', content: 'Amnis — Policy-Based AmneziaWG 3.1+ Engine for Keenetic & OpenWrt' }],
    ['meta', { property: 'og:description', content: 'Single-binary Go daemon (~15–19 MB VmRSS) with DNS micro-proxy, IPSet/nftables PBR, per-device MAC policies, and an opt-in 78.9 KB Svelte 5 PWA WebUI for Keenetic & OpenWrt.' }],
    ['meta', { name: 'twitter:card', content: 'summary_large_image' }],
  ],

  locales: {
    root: {
      label: 'English',
      lang: 'en-US',
      description: 'Policy-Based VPN Routing, DNS Micro-Proxy & AmneziaWG 3.1+ Engine for Keenetic & OpenWrt Routers',
      themeConfig: {
        nav: [
          { text: 'Keenetic', link: '/how-to/installation-and-setup' },
          { text: 'OpenWrt', link: '/how-to/openwrt-setup' },
          { text: 'Architecture', link: '/explanation/amnis-architecture' },
          { text: 'CLI & Config', link: '/reference/cli-and-config-spec' },
          { text: 'Roadmap', link: '/roadmap' },
        ],
        sidebar: enSidebar,
        footer: {
          message: 'Released under the GNU AGPL-3.0-only License.',
          copyright: 'Amnis Project — AmneziaWG 3.1+ Orchestrator for Keenetic & OpenWrt',
        },
      },
    },
    ru: {
      label: 'Русский',
      lang: 'ru-RU',
      link: '/ru/',
      description: 'Выборочная маршрутизация AmneziaWG 3.1+, DNS микро-прокси и политики устройств для роутеров Keenetic и OpenWrt',
      themeConfig: {
        nav: [
          { text: 'Keenetic', link: '/ru/how-to/installation-and-setup' },
          { text: 'OpenWrt', link: '/ru/how-to/openwrt-setup' },
          { text: 'Архитектура', link: '/ru/explanation/amnis-architecture' },
          { text: 'CLI и конфиг', link: '/ru/reference/cli-and-config-spec' },
          { text: 'Дорожная карта', link: '/ru/roadmap' },
        ],
        sidebar: ruSidebar,
        outline: { label: 'На этой странице' },
        docFooter: { prev: 'Предыдущая', next: 'Следующая' },
        darkModeSwitchLabel: 'Тема',
        sidebarMenuLabel: 'Меню',
        returnToTopLabel: 'Наверх',
        langMenuLabel: 'Сменить язык',
        footer: {
          message: 'Распространяется под лицензией GNU AGPL-3.0-only.',
          copyright: 'Amnis Project — оркестратор AmneziaWG 3.1+ для Keenetic и OpenWrt',
        },
      },
    },
  },

  themeConfig: {
    logo: { light: '/logo-mark-light.svg', dark: '/logo-mark.svg' },
    siteTitle: 'AMNIS',
    socialLinks: [
      { icon: 'github', link: 'https://github.com/AmnisProject/amnis' },
    ],
    search: {
      provider: 'local',
    },
  },
});
