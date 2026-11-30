package provider

func collect(events *[]string) func(Event) {
	return func(e Event) {
		switch {
		case e.Session != "":
			*events = append(*events, "session:"+e.Session)
		case e.Tool != nil:
			*events = append(*events, "tool:"+e.Tool.Name+":"+e.Tool.State)
		default:
			*events = append(*events, "text:"+e.Text)
		}
	}
}
