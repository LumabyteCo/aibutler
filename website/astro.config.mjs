import { defineConfig } from 'astro/config';
import starlight from '@astrojs/starlight';

export default defineConfig({
  site: 'https://www.aibutler.dev',
  integrations: [
    starlight({
      title: 'AI Butler',
      description: 'The open-source AI agent that connects everything.',
      social: [
        { icon: 'github', label: 'GitHub', href: 'https://github.com/LumabyteCo/aibutler' },
      ],
      customCss: ['./src/styles/custom.css'],
      components: {
        Head: './src/components/Head.astro',
      },
      // Favicon — same butler-hat icon used in the in-app PWA (lives in
      // both repos so the visual identity stays consistent). SVG scales
      // crisply at every size; the PNGs are fallbacks for browsers that
      // need them and for iOS home-screen install.
      favicon: '/favicon.svg',
      head: [
        {
          tag: 'link',
          attrs: {
            rel: 'icon',
            type: 'image/png',
            sizes: '192x192',
            href: '/favicon-192.png',
          },
        },
        {
          tag: 'link',
          attrs: {
            rel: 'icon',
            type: 'image/png',
            sizes: '512x512',
            href: '/favicon-512.png',
          },
        },
        {
          tag: 'link',
          attrs: {
            rel: 'apple-touch-icon',
            href: '/apple-touch-icon.png',
          },
        },
        {
          tag: 'meta',
          attrs: { name: 'theme-color', content: '#16213e' },
        },
      ],
      sidebar: [
        {
          label: 'Getting Started',
          items: [{ autogenerate: { directory: 'getting-started' } }],
        },
        {
          label: 'Channels',
          items: [{ autogenerate: { directory: 'channels' } }],
        },
        {
          label: 'Features',
          items: [{ autogenerate: { directory: 'features' } }],
        },
        {
          label: 'Agent Ecosystem',
          items: [{ autogenerate: { directory: 'ecosystem' } }],
        },
        {
          label: 'Security',
          items: [{ autogenerate: { directory: 'security' } }],
        },
        {
          label: 'Deployment',
          items: [{ autogenerate: { directory: 'deploy' } }],
        },
        {
          label: 'Configuration & CLI',
          items: [{ autogenerate: { directory: 'config' } }],
        },
      ],
    }),
  ],
});
