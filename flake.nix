{
  description = "Leftlane agent client test toolchain. One pinned shell that provides every real client, no npm in CI.";

  nixConfig = {
    extra-substituters = [ "https://cache.numtide.com" ];
    extra-trusted-public-keys = [
      "niks3.numtide.com-1:DTx8wZduET09hRmMtKdQDxNNthLQETkc/yaX7M4qK0g="
    ];
  };

  inputs = {
    llm-agents.url = "github:numtide/llm-agents.nix";
    nixpkgs.follows = "llm-agents/nixpkgs";
  };

  outputs =
    { self, nixpkgs, llm-agents }:
    let
      forAllSystems = nixpkgs.lib.genAttrs [
        "x86_64-linux"
        "aarch64-linux"
        "x86_64-darwin"
        "aarch64-darwin"
      ];
    in
    {
      devShells = forAllSystems (
        system:
        let
          pkgs = nixpkgs.legacyPackages.${system};
          agents = llm-agents.packages.${system};
          common = [
            pkgs.bubblewrap
            pkgs.git
            pkgs.go
            pkgs.socat
          ];
          sourceHookTools = [ pkgs.perl pkgs.jq ];
          opencode = pkgs.writeShellScriptBin "opencode" ''
            exec ${agents.opencode2}/bin/opencode2 "$@"
          '';
          shell = clientPackages: sourceHooks: pkgs.mkShell {
            packages = common ++ clientPackages ++ pkgs.lib.optionals sourceHooks sourceHookTools;
          };
        in
        {
          default = shell [ agents.claude-code agents.codex agents.gemini-cli agents.grok opencode ] true;
          "claude-packaged" = shell [ agents.claude-code ] false;
          "claude-source" = shell [ agents.claude-code ] true;
          "codex-packaged" = shell [ agents.codex ] false;
          "codex-source" = shell [ agents.codex ] true;
          "gemini-packaged" = shell [ agents.gemini-cli ] false;
          "gemini-source" = shell [ agents.gemini-cli ] true;
          "grok-packaged" = shell [ agents.grok ] false;
          "grok-source" = shell [ agents.grok ] true;
          "opencode-packaged" = shell [ opencode ] false;
          "opencode-source" = shell [ opencode ] true;
        }
      );
    };
}
