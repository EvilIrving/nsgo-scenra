// Retakes the READMEs' screenshots, en/app-light.png and zh/app-light.png,
// from Scenra's demo build on macOS: the real app showing a scripted
// conversation (cmd/scenra/demo.go) beside the music app designed in
// music/, whose en/ and zh/ are the same project in each language, so the
// images need no agent CLI. Run `node .github/screenshots/take.mjs` (or
// bun) from anywhere after changing the app's look. It needs a screen;
// quit any demo still open first, as it captures the first window it finds.
import { execFileSync, spawn } from 'node:child_process';
import { cpSync, mkdirSync, mkdtempSync, rmSync } from 'node:fs';
import os from 'node:os';
import path from 'node:path';
import { fileURLToPath } from 'node:url';

if (process.platform !== 'darwin') {
  console.error('The screenshots need macOS: they capture a native NSGo window.');
  process.exit(1);
}

const screens = path.dirname(fileURLToPath(import.meta.url));
const repo = path.resolve(screens, '..', '..');
// Outside the repository, so the sidebar shows no Git changes.
const scratch = mkdtempSync(path.join(os.tmpdir(), 'scenra-screenshots-'));
const binary = path.join(scratch, 'scenra-demo');

// The files the shot opens, in turn, from the project's folder; the
// conversation then shows over the canvas.
const open = ['desktop-discover.scenra', 'desktop-now-playing.scenra'];
const locales = { en: ['(en)', 'en_US'], zh: ['(zh-Hans)', 'zh_CN'] };

const sleep = (ms) => new Promise((resolve) => setTimeout(resolve, ms));

function windowID() {
  try {
    return execFileSync('xcrun', ['swift', path.join(screens, 'window-id.swift'), 'scenra-demo'], {
      encoding: 'utf8',
      stdio: ['ignore', 'pipe', 'ignore'],
    }).trim();
  } catch {
    return '';
  }
}

async function capture(lang) {
  // A HOME of the demo's own, so the user's tabs, conversations and
  // settings are neither read nor changed, and a fresh copy of the
  // project, which the app saves in its canonical form.
  const home = path.join(scratch, 'home');
  const project = path.join(scratch, 'music');
  rmSync(home, { recursive: true, force: true });
  rmSync(project, { recursive: true, force: true });
  mkdirSync(home, { recursive: true });
  cpSync(path.join(screens, 'music', lang), project, { recursive: true });

  const env = {
    ...process.env,
    HOME: home,
    SCENRA_DEMO_OPEN: open.map((file) => path.join(project, file)).join(':'),
    SCENRA_DEMO_APPEARANCE: 'light',
    SCENRA_DEMO_LANG: lang,
    SCENRA_DEMO_CHAT: '1',
  };
  const [languages, locale] = locales[lang];
  const output = path.join(screens, lang, 'app-light.png');
  const child = spawn(binary, ['-AppleLanguages', languages, '-AppleLocale', locale], { cwd: repo, env, stdio: 'ignore' });

  try {
    let id = '';
    for (let attempt = 0; attempt < 80 && !id; attempt++) {
      await sleep(100);
      if (child.exitCode !== null) throw new Error('The demo exited before its window opened.');
      id = windowID();
    }
    if (!id) throw new Error('The demo window did not appear.');
    // The demo opens a file a second, then the conversation.
    await sleep(1500 + (open.length + 1) * 1000);

    mkdirSync(path.dirname(output), { recursive: true });
    execFileSync('screencapture', ['-x', '-o', `-l${id}`, output], { stdio: 'inherit' });
    console.log(`wrote ${path.relative(repo, output)}`);
  } finally {
    child.kill('SIGTERM');
    await Promise.race([new Promise((resolve) => child.once('exit', resolve)), sleep(2000)]);
  }
}

try {
  console.log('Building the demo…');
  execFileSync('go', ['build', '-tags', 'scenrademo', '-o', binary, './cmd/scenra'], { cwd: repo, stdio: 'inherit' });
  for (const lang of Object.keys(locales)) {
    await capture(lang);
  }
} finally {
  rmSync(scratch, { recursive: true, force: true });
}
