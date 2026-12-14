// Takes one screenshot of overview.html per frame. Usage: node render.cjs <frames dir> <fps>
// CHROMIUM may name a Chromium binary to use instead of the one Playwright would download.
const path = require('path');
const { chromium } = require('playwright');

async function main() {
  const [outDir, fps] = [process.argv[2], Number(process.argv[3] || 15)];
  const browser = await chromium.launch({ executablePath: process.env.CHROMIUM || undefined });
  const page = await browser.newPage({ viewport: { width: 1200, height: 640 } });
  await page.goto('file://' + path.join(__dirname, 'overview.html'));
  await page.evaluate(() => document.fonts.ready);
  const duration = await page.evaluate(() => window.DURATION);
  const frames = Math.round(duration * fps);
  for (let i = 0; i < frames; i++) {
    await page.evaluate((t) => window.render(t), i / fps);
    await page.locator('#stage').screenshot({ path: path.join(outDir, `f${String(i).padStart(4, '0')}.png`) });
  }
  await browser.close();
}

main().catch((err) => { console.error(err); process.exit(1); });
