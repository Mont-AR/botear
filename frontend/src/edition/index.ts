import Welcome from './Welcome.svelte';
import type { Edition } from './types';

/** Botear local: una sola persona, que es la dueña. */
export const edition: Edition = {
  words: {
    group: 'Settings',
    settings: {
      label: 'Business',
      title: 'Business',
      description: 'Your business details for this Botear installation.',
      name: 'Business name',
      owner: 'Account',
    },
  },
  Welcome,
  screens: [],
  pages: [],
};
