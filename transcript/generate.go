package transcript

// Tests that need a transcript read to fail use a mock of io.ReaderAt, which
// mockgen generates here, instead of a hand-written reader. The mock fails the
// test if an expected read does not happen, happens at a different offset, or
// is followed by an extra read.

//go:generate go tool mockgen -write_command_comment=false -destination=iomock/io.go -package=iomock io ReaderAt
