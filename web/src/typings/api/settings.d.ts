declare namespace Api {
  /**
   * namespace Settings
   *
   * backend api module: runtime settings overrides (global outbound proxy)
   */
  namespace Settings {
    /** service.ProxySettingView */
    interface ProxySetting {
      /** effective outbound proxy ("" = direct egress) */
      url: string;
      /** where url came from */
      source: 'override' | 'yaml' | 'none';
      /** the static yaml value (what an override shadows / a clear resumes) */
      yaml_url: string;
    }
  }
}
