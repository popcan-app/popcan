# agenttools/images

Image tools for skills and agents: `Decode` (PNG, JPEG, GIF, WebP), `Encode` (PNG, JPEG), `Crop`, `Resize` (Catmull-Rom; one side 0 keeps the ratio), `Thumb`, `Compare` (share of changed pixels with a tolerance, the bounding box of the change, and the Hamming distance of 64-bit dHashes) and `DHash`.

Limits: input ≤ 32 MiB; the header is read first and images over 40 megapixels or 32768 px a side are refused before decoding (decompression bombs); outputs ≤ 8192 px a side. Errors are `agenttools.ErrInvalid` or `ErrTooLarge`. Pure functions, safe for concurrent use; `Decode` has a fuzz target.
