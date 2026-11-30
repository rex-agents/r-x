import { execFileSync } from 'node:child_process';

/** A docs page's URL under the site's base, e.g. docs('rux/actions/') -> /r-x/rux/actions/. */
export const docs = (path: string) => `${import.meta.env.BASE_URL.replace(/\/$/, '')}/${path}`;

export const repo = 'https://github.com/rex-agents/r-x';
export const install = 'brew install rex-agents/tap/r-x';

const newest = (lines: string) =>
  lines
    .split('\n')
    .map((l) => l.trim().replace(/^.*refs\/tags\//, ''))
    .filter((t) => /^v\d+\.\d+\.\d+$/.test(t))
    .sort((a, b) => b.localeCompare(a, 'en', { numeric: true }))[0];

const git = (...args: string[]) => {
  try {
    return execFileSync('git', args, { encoding: 'utf8', timeout: 15000, stdio: ['ignore', 'pipe', 'ignore'] });
  } catch {
    return '';
  }
};

/**
 * The newest release tag (v1.2.3): RX_VERSION, else the checkout's tags, else the remote's (CI checks out
 * shallow, without tags). Undefined when none of these answers; the hero then leaves the badge out.
 */
export const version: string | undefined =
  process.env.RX_VERSION || newest(git('tag', '--list', 'v*')) || newest(git('ls-remote', '--tags', '--refs', repo));
