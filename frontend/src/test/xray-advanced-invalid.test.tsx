import { useState } from 'react';
import { act, fireEvent, screen } from '@testing-library/react';
import { MemoryRouter } from 'react-router';
import { describe, expect, it, vi } from 'vitest';

import XrayPage from '@/pages/xray/XrayPage';
import { renderWithProviders } from './test-utils';

const saveAll = vi.fn();

vi.mock('@/hooks/useXraySetting', () => ({
  useXraySetting: () => {
    const [templateSettings, setTemplateSettings] = useState({ routing: { rules: [] } });
    return {
      fetched: true,
      spinning: false,
      saveDisabled: false,
      fetchError: '',
      xraySetting: '{}',
      setXraySetting: vi.fn(),
      templateSettings,
      setTemplateSettings,
      inboundTags: [],
      clientReverseTags: [],
      fetchAll: vi.fn(),
      saveAll,
      resetToDefault: vi.fn(),
    };
  },
}));
vi.mock('@/components/form', () => ({
  JsonEditor: ({ value, onChange }: { value: string; onChange: (next: string) => void }) => (
    <textarea aria-label="JSON" value={value} onChange={(e) => onChange(e.target.value)} />
  ),
}));

const editor = () => screen.getByRole('textbox', { name: 'JSON' }) as HTMLTextAreaElement;
const save = () => fireEvent.click(screen.getByRole('button', { name: 'Save' }));
const pick = (name: string) => fireEvent.click(screen.getByRole('radio', { name }));

describe('XrayPage advanced section views', () => {
  it('refuses to save while a section holds invalid JSON, and keeps the text', async () => {
    renderWithProviders(
      <MemoryRouter initialEntries={['/xray#advanced']}>
        <XrayPage />
      </MemoryRouter>,
    );
    await act(async () => {});

    pick('Routing Rules');
    fireEvent.change(editor(), { target: { value: '[{"type":"field"},]' } });
    pick('Outbounds');
    save();
    expect(saveAll).not.toHaveBeenCalled();
    expect(editor().value).toBe('[{"type":"field"},]');

    fireEvent.change(editor(), { target: { value: '[{"type":"field"}]' } });
    save();
    expect(saveAll).toHaveBeenCalledTimes(1);
  });
});
