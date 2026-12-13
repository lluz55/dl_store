/// Where the store lives. Same values as the dl-store-mcp defaults.
class StoreConfig {
  static const baseUrl = 'https://dl-conn.tailb4704.ts.net';
  static const prefix = '/store';

  /// dl_conn host key: the app sends it the discover_services DM.
  static const dlConnHostNpub = 'npub1aqhxgs6ffpngjakhfy8hertd5argh5nvh57cha8fld222fvhlpfqdrth77';

  /// Relays shared with dl_conn and the store's push.
  static const relays = [
    'wss://relay.damus.io',
    'wss://nos.lol',
    'wss://relay.primal.net',
    'wss://nostr.mom',
    'wss://relay.snort.social',
  ];

  static String storeUrl(String path) => '$baseUrl$prefix$path';
}
