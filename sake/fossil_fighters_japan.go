package sake

// Super Kaseki Horider, the Japanese release of Fossil Fighters: Champions, uses the same GameSpy name (dental2ds)
// and field names, but keeps its teams in tbl_main instead of tbl_main_na.
func init() {
	TableDefinitions["dental2ds/tbl_main"] = TableDefinitions["dental2ds/tbl_main_na"]
}
