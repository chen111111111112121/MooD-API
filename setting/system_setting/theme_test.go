/*
Copyright (C) 2023-2026 QuantumNous

This program is free software: you can redistribute it and/or modify
it under the terms of the GNU Affero General Public License as
published by the Free Software Foundation, either version 3 of the
License, or (at your option) any later version.

This program is distributed in the hope that it will be useful,
but WITHOUT ANY WARRANTY; without even the implied warranty of
MERCHANTABILITY or FITNESS FOR A PARTICULAR PURPOSE. See the
GNU Affero General Public License for more details.

You should have received a copy of the GNU Affero General Public License
along with this program. If not, see <https://www.gnu.org/licenses/>.

For commercial licensing, please contact support@quantumnous.com
*/
package system_setting

import "testing"

func TestResolveInitialFrontendTheme(t *testing.T) {
	tests := []struct {
		name  string
		value string
		want  string
	}{
		{name: "default frontend", value: "default", want: "default"},
		{name: "classic frontend", value: "classic", want: "classic"},
		{name: "normalizes whitespace and case", value: " Default ", want: "default"},
		{name: "empty keeps protected upstream default", value: "", want: "classic"},
		{name: "invalid keeps protected upstream default", value: "mood", want: "classic"},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := resolveInitialFrontendTheme(tt.value); got != tt.want {
				t.Fatalf("resolveInitialFrontendTheme(%q) = %q, want %q", tt.value, got, tt.want)
			}
		})
	}
}
