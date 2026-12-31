# Restore Renovate updates

Resolve [issue 26](https://github.com/jtrull101/tcpview/issues/26) and let Renovate propose the indirect `golang.org/x/net` update. Preserve the shared release delay, security alerts, review and merge policy. Leave dependency versions for Renovate to propose.

- [x] Compare the [public preset](https://github.com/jtrull101/renovate-config/blob/main/renovate-policy.json) with the private policy. Both returned Git blob `83620f02e616a310b78a29c7ba863fb1810cc860`.
- [x] Obtain approval for the public preset and the single indirect module rule. Renovate's [hosted app restriction](https://docs.renovatebot.com/getting-started/private-packages/#private-presets-with-public-repositories) prevents this public repository from using its private preset.
- [x] Confirm the broken reference and disabled module, switch to the named public preset and enable only the matching [Go indirect dependency](https://docs.renovatebot.com/modules/manager/gomod/).
- [x] Check the real configuration, resolved rules and disabled neighbors. Run the repository gates.
- [ ] After merge, verify the hosted run and confirm the configuration issue clears.

| Coverage | Scenario | Result |
| --- | --- | --- |
| Unit | Check the public preset and the manager, type and package selectors | Passed under the race detector. The original policy failed both checks |
| Integration | Run Renovate 44.239.1 with the real Go manager, public preset and current go.mod | Strict validation and GitHub resolution passed. Hosted execution blocked until merge |
| Positive | Enable indirect x/net and preserve the inherited settings | Passed. Seven days, squash merge, major approval and vulnerability alerts retained |
| Negative | Check unrelated managers, direct requirements and neighboring indirect modules | Passed. Only x/net changed among 22 indirect modules |
| Stress | Apply the local rule to 10,000 dependencies, including near matches | Passed. Only the 100 exact matches enabled |
| Chaos | Reference a missing preset in an isolated run, then restore the correct GitHub reference | Passed. The resolver rejected the missing preset and recovered |
| Load | Check counts and elapsed time over the 10,000 inputs | Passed in 96 ms against a ten-second budget |
| Mutation | Replace or combine presets, remove or broaden selectors, disable the update or append a wildcard rule | Passed. All nine configurations rejected |

The strict documentation build and first `make check` passed with 97.7% aggregate coverage. The additional wildcard regression passed. The next full race run exceeded both store load deadlines. Those failures also reproduced under the full race detector without the mutation run. Track their resolution with the [archive performance work](../terminal-rate/plan.md).

The hosted run requires publication and a merge to the default branch. This change does not authorize either action.
