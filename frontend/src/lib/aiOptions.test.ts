import { describe, expect, it } from 'vitest';
import { checkOptions, effortOptions, fitOptions, noOptionsHint, thinkingOptions } from './aiOptions';
import type { AiModel } from './types';

const opus55: AiModel = { id: 'claude-opus-5-5', name: 'Claude Opus 5.5', thinking: ['adaptive'], efforts: ['low', 'medium', 'high', 'xhigh', 'max'] };
const opus5: AiModel = { id: 'claude-opus-5', name: 'Claude Opus 5', thinking: ['adaptive', 'off'], efforts: ['low', 'medium', 'high', 'xhigh', 'max'] };
const haiku: AiModel = { id: 'claude-haiku-4-5', name: 'Claude Haiku 4.5', thinking: ['enabled', 'off'], efforts: [] };

describe('opciones avanzadas de la IA', () => {
  it('muestra solo lo que admite el modelo', () => {
    expect(thinkingOptions(opus55, '').map((item) => item.label)).toEqual(["Model's default", 'Think']);
    expect(thinkingOptions(haiku, '').map((item) => item.value)).toEqual(['', 'enabled', 'off']);
    expect(effortOptions(haiku, '', '')).toHaveLength(1);
  });

  it('sin pensar, el esfuerzo llega hasta High', () => {
    expect(effortOptions(opus5, 'off', '').map((item) => item.value)).toEqual(['', 'low', 'medium', 'high']);
  });

  it('conserva un valor guardado aunque no se hayan cargado los modelos', () => {
    expect(thinkingOptions(null, 'off').map((item) => item.value)).toEqual(['', 'off']);
    expect(effortOptions(null, '', 'high').map((item) => item.value)).toEqual(['', 'high']);
  });

  it('al cambiar de modelo saca lo que el nuevo no admite', () => {
    expect(fitOptions(haiku, 'adaptive', 'high')).toEqual({ thinking: '', effort: '' });
    expect(fitOptions(opus5, 'off', 'max')).toEqual({ thinking: 'off', effort: '' });
    expect(fitOptions(null, 'off', 'max')).toEqual({ thinking: 'off', effort: 'max' });
  });

  it('valida igual que el servicio', () => {
    expect(checkOptions('anthropic', 'claude-opus-5', 0, 'adaptive', 'high')).toBe('');
    expect(checkOptions('anthropic', 'claude-opus-5', 100, '', '')).toContain('between 256');
    expect(checkOptions('anthropic', 'claude-opus-5', 32000, '', '')).toContain('16,000');
    expect(checkOptions('anthropic', 'claude-haiku-4-5', 1000, 'enabled', '')).toContain('2,048');
    expect(checkOptions('openai', 'gpt-5.5', 0, 'off', '')).toContain("doesn't let you set the thinking");
    expect(checkOptions('anthropic', 'claude-opus-5-5', 0, 'off', '')).toContain('always thinks');
    expect(checkOptions('anthropic', 'claude-opus-5', 0, 'off', 'max')).toContain('Low, Medium or High');
    expect(checkOptions('openai', 'gpt-5.5', 0, '', 'xhigh')).toBe('Choose an effort level.');
    expect(checkOptions('openai', 'gpt-4o', 0, '', 'low')).toContain("doesn't reason");
    expect(checkOptions('openai', 'gpt-5-chat-latest', 0, '', 'low')).toContain("doesn't reason");
    expect(checkOptions('deepseek', 'deepseek-chat', 0, '', 'low')).toContain("doesn't let you set the effort");
  });
});

describe('noOptionsHint', () => {
  it('dice qué falta según el estado de la lista', () => {
    expect(noOptionsHint('anthropic', '', false, false, true)).toContain("couldn't be loaded");
    expect(noOptionsHint('anthropic', '', false, false)).toContain('Load the models');
    expect(noOptionsHint('anthropic', '', true, false)).toContain('Choose a model');
    expect(noOptionsHint('anthropic', 'claude-x', true, false)).toContain("isn't in the provider's list");
    expect(noOptionsHint('anthropic', 'claude-x', true, true)).toContain("doesn't have thinking options");
  });

  it('con Gemini, Groq, OpenRouter y OpenCode el pensamiento queda como lo trae el modelo', () => {
    for (const provider of ['gemini', 'groq', 'openrouter', 'opencode'] as const) {
      expect(noOptionsHint(provider, 'x', true, true)).toContain("doesn't set the thinking");
      expect(checkOptions(provider, 'openai/gpt-5.5', 0, '', 'low')).toContain("doesn't let you set the effort");
    }
  });
});

describe('alwaysThinks', () => {
  it('reconoce el modelo detrás de una pasarela', () => {
    expect(checkOptions('anthropic', 'us.anthropic.claude-opus-5-5', 0, 'off', '')).toContain('always thinks');
    expect(checkOptions('anthropic', 'anthropic/claude-sonnet-5-5', 0, 'off', '')).toBe('');
    expect(checkOptions('anthropic', 'anthropic/claude-opus-5.5', 0, 'off', '')).toContain('always thinks');
    expect(checkOptions('openai', 'openai/o3', 0, '', 'high')).toBe('');
  });
});
