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
          # The v2 package installs its binary as `opencode2`. The test
          # harness and user projects call it `opencode`.
          opencode = pkgs.writeShellScriptBin "opencode" ''
            exec ${agents.opencode2}/bin/opencode2 "$@"
          '';
          common = [
            pkgs.bubblewrap
            pkgs.git
            pkgs.go
            # Source hooks still call Perl and jq until #111 removes them
            # from the fixtures. The packaged CLI needs neither.
            pkgs.perl
            pkgs.jq
            pkgs.socat
          ];
          shell = packages: pkgs.mkShell { packages = packages ++ common; };
        in
        {
          default = shell [
            agents.claude-code
            agents.codex
            agents.gemini-cli
            agents.grok
            opencode
            agents.opencode2
          ];
          claude = shell [ agents.claude-code ];
          codex = shell [ agents.codex ];
          gemini = shell [ agents.gemini-cli ];
          grok = shell [ agents.grok ];
          opencode = shell [
            opencode
            agents.opencode2
          ];
        }
      );
    };
}
