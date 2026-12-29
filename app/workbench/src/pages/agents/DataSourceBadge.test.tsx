import React from 'react';
import { beforeAll, describe, expect, it } from 'vitest';
import { render } from '../../__tests__/setup';
import { useTestI18nLanguage } from '@shared/testing/i18n';
import { DataSourceBadge } from './DataSourceBadge';

beforeAll(async () => {
  await useTestI18nLanguage('zh');
});

describe('DataSourceBadge', () => {
  it('renders nothing in real mode', () => {
    const { container } = render(<DataSourceBadge source="real" />);
    expect(container.querySelector('[data-data-source]')).toBeNull();
  });

  it('renders an unavailable pill in unavailable mode', () => {
    const { container } = render(<DataSourceBadge source="unavailable" />);
    const badge = container.querySelector('[data-data-source="unavailable"]');
    expect(badge).not.toBeNull();
    expect(badge?.textContent).toContain('当前不可用');
  });
});
