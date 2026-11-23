import { describe, expect, it } from 'vitest';
import { buildVscodeFileUri, buildVscodeTerminalUri } from './vscode';

describe('buildVscodeFileUri', () => {
  it('joins POSIX roots and relative paths', () => {
    expect(buildVscodeFileUri('gitops/apps', '/home/user/kintsugi', 'posix')).toBe(
      'vscode://file/home/user/kintsugi/gitops/apps'
    );
  });

  it('normalises slashes and trailing separators', () => {
    expect(buildVscodeFileUri('/gitops/apps/', '/home/user/kintsugi///', 'posix')).toBe(
      'vscode://file/home/user/kintsugi/gitops/apps/'
    );
    expect(buildVscodeFileUri('gitops\\apps', 'home/user/kintsugi', 'posix')).toBe(
      'vscode://file/home/user/kintsugi/gitops/apps'
    );
  });

  it('builds Windows drive-letter URIs', () => {
    expect(buildVscodeFileUri('gitops/apps', 'C:\\Users\\dev\\kintsugi', 'windows')).toBe(
      'vscode://file/C:/Users/dev/kintsugi/gitops/apps'
    );
  });

  it('returns the root when no relative path is given', () => {
    expect(buildVscodeFileUri('', '/srv/kintsugi', 'posix')).toBe('vscode://file/srv/kintsugi');
  });
});

describe('buildVscodeTerminalUri', () => {
  it('URL-encodes the command', () => {
    expect(buildVscodeTerminalUri('kubectl get pods -A && echo "hi"')).toBe(
      'vscode://concatn8.kintsugi-bridge/terminal?cmd=kubectl%20get%20pods%20-A%20%26%26%20echo%20%22hi%22'
    );
  });
});
