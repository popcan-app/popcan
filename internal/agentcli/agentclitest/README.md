# agentclitest

The conformance suite of `agentcli.Adapter`: digest-pinned image, non-root user, checksums, no secrets in arguments or environment, resume and model passed on, garbage ignored, and recorded output that ends in exactly one final event without the vendor's words. Every adapter runs `agentclitest.Run` with output recorded from its real CLI.
