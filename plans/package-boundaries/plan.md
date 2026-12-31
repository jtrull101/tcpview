# Package boundaries

Use depguard in the existing pinned golangci-lint to enforce the production dependency graph. Keep the store and filter independent of packet decoders and the terminal. Check package placement across build tags. Verify the gate fails on a forbidden dependency in each layer.

- [x] Verify the current source tree and production dependencies.
- [x] Run independent valid and invalid fixtures through the actual linter.
- [x] Run standard gates and validate CI wiring.

Unit checks cover package naming and placement. Integration exercises the actual linter on an isolated module. Positive and negative tests verify allowed imports and injected violations. Dependency mutations exercise the policy. Stress, chaos and sustained runtime load are inapplicable to static rules with no service or runtime workload.

Before enabling depguard, all seven invalid edges passed. The configured linter rejected every injected edge while accepting the valid module. The Go compiler also rejects import cycles. The package placement test examines every Go file under internal, including platform-specific sources. Linux CI invokes make check with the existing pinned linter and keeps its separate mutation gate. Local actionlint validated the workflow.
