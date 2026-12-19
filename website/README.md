# AI Butler — Website & Docs

This directory (inside the public [`LumabyteCo/aibutler`](https://github.com/LumabyteCo/aibutler) repository) contains both the **marketing landing page** and the **full documentation site** for AI Butler. It's built with [Astro](https://astro.build) + [Starlight](https://starlight.astro.build), deploys to Vercel, and serves both `aibutler.dev` and `docs.aibutler.dev`.

## Structure

```
website/
├─ src/
│  ├─ content/
│  │  ├─ docs/              ← Starlight docs pages
│  │  │  ├─ index.md        ← Landing page (splash)
│  │  │  ├─ faq.md          ← FAQ page
│  │  │  ├─ getting-started/
│  │  │  ├─ channels/
│  │  │  ├─ features/
│  │  │  ├─ ecosystem/
│  │  │  ├─ security/
│  │  │  ├─ deploy/
│  │  │  └─ config/
│  │  └─ content.config.ts  ← Starlight content collection config
│  ├─ styles/
│  │  └─ custom.css
│  └─ assets/               ← Images, screenshots, diagrams
├─ public/                  ← Static files (favicon, robots.txt, etc.)
├─ astro.config.mjs         ← Astro + Starlight configuration
├─ package.json
└─ vercel.json              ← Vercel deployment config
```

## Development

```bash
# Install dependencies
npm install

# Dev server (http://localhost:4321)
npm run dev

# Production build
npm run build

# Preview the production build
npm run preview
```

## Deployment

The site is a static Astro build: `npm run build` writes `dist/`. `vercel.json` configures Vercel (framework, headers, clean URLs). If the Vercel project deploys from the public repository, set its **Root Directory** to `website`; both `aibutler.dev` and `docs.aibutler.dev` point at the same project.

1. Push to `main` → the website build runs in CI (`Website build` job) and Vercel deploys
2. Both subdomains are mapped to the same project
3. SSL is automatic (Let's Encrypt via Vercel)

See `vercel.json` for the deployment configuration.

## Content edits

**Marketing landing page:** `src/content/docs/index.md`

**Individual docs pages:** `src/content/docs/<section>/<page>.md`

**FAQ:** `src/content/docs/faq.md`

**Sidebar nav:** `astro.config.mjs` (Starlight config)

## Related

- **Main code repo:** [`LumabyteCo/aibutler`](https://github.com/LumabyteCo/aibutler)
- **Production docs:** [docs.aibutler.dev](https://docs.aibutler.dev)
- **Landing page:** [aibutler.dev](https://aibutler.dev)
- **License:** Apache 2.0 (same as the main project)
