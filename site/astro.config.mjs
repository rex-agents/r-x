import { defineConfig } from 'astro/config';
import starlight from '@astrojs/starlight';

// SITE and BASE come from actions/configure-pages in CI; the defaults are the project site.
export default defineConfig({
  site: process.env.SITE ?? 'https://rex-agents.github.io',
  base: process.env.BASE ?? '/r-x',
  vite: {
    // The landing page is copied to src/content/docs/ by scripts/sync-docs.mjs, so it imports its
    // sections through this alias rather than a relative path.
    resolve: { alias: { '@landing': new URL('./src/components/landing', import.meta.url).pathname } },
  },
  integrations: [
    starlight({
      title: 'r-x',
      description: 'Isolated agent VMs, their credentials, and a multi-agent harness: rox, rix and rux.',
      social: [{ icon: 'github', label: 'GitHub', href: 'https://github.com/rex-agents/r-x' }],
      editLink: { baseUrl: 'https://github.com/rex-agents/r-x/edit/main/' },
      customCss: ['@fontsource-variable/jetbrains-mono/index.css', './src/styles/custom.css'],
      // Only the landing page has a hero; Hero.astro renders the design there.
      components: { Hero: './src/components/Hero.astro' },
      // Order inside a group comes from `sidebar.order` in each page's frontmatter.
      sidebar: [
        {
          label: 'Getting started',
          items: [
            { label: 'Installation', slug: 'getting-started/installation' },
            { label: 'Quick start', slug: 'getting-started/quick-start' },
            { label: 'How rux, rox and rix fit together', slug: 'architecture' },
          ],
        },
        { label: 'Using rux', items: [{ autogenerate: { directory: 'rux' } }] },
        { label: 'Managing credentials with rix', items: [{ autogenerate: { directory: 'rix' } }] },
        { label: 'Managing VMs with rox', items: [{ autogenerate: { directory: 'rox' } }] },
      ],
    }),
  ],
});
