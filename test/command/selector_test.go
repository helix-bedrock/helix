package command_test

import (
	"testing"

	"github.com/helix-bedrock/helix/command"
)

// TestSelectorArgs checks which selectors are read, and what is wrong with the others: the
// token a syntax error points at, or the error's key.
func TestSelectorArgs(t *testing.T) {
	for line, want := range map[string]string{
		"@e": "", "@initiator[name=a]": "", "@e [type=cow]": "", "@e[ type = Cow ]": "", "@e[TYPE=!cow,type=!pig]": "",
		"@e[tag=,tag=!]": "", "@e[tag=!a,tag=\"b c\"]": "", "@e[name=! a-b]": "", "@e[name=5a]": "", "@e[name=\"a]b,c\"]": "",
		"@e[x=1,y=2.5,z=~3]": "", "@e[x=~]": "", "@e[r=4,rm=2.0]": "", "@e[dx=-5,dy=4,dz=3.]": "", "@e[c=-1]": "",
		"@e[rx=42,rxm=30,ry=-90,rym=90]": "", "@e[l=10,lm=4]": "", "@e[m = +1]": "", "@e[m=!d]": "",
		"@e[scores={objective=3}]": "", "@e[hasitem=[{item=apple},{item=stick,data=0}]]": "", "@s[type=cow]": "",
		"foo": "", "\"foo bar\"": "", "a-b": "",

		"@E": "@E", "@x": "@x", "@all": "@all", "@": "@", "@e[]": "]", "@e[": "end", "@e[type=cow": "end",
		"@e[type=cow,]": "]", "@e[,type=cow]": ",", "@e[foo=1]": "foo", "@e[type]": "]", "@e[type cow]": "cow",
		"@e[type=5]": "5", "@e[type=nosuch]": "nosuch", "@e[type=\"cow\"]": "\"cow\"]", "@e[name=]": "]", "@e[name=5]": "5",
		"@e[name=a b]": "b", "@e[name=!!a]": "!", "@e[name=a+b]": "+b", "@e[tag=1.5]": "1.5", "@e[family=]": "]",
		"@e[m = -1]": "-1", "@e[m=foo]": "foo", "@e[c=1.5]": "1.5", "@e[c=!1]": "!", "@e[dx=true]": "true", "@e[dx=~1]": "~1",
		"@e[x=hi]": "hi", "@e[x=^3]": "^3", "@e[x=~ 1]": "1", "@e[r=1e3]": "1e3", "@e[l=-1]": "-1", "@e[scores={}]": "}",
		"@e[scores=1]": "1", "@e[hasitem={}]": "}", "@e[hasitem=1]": "1", "5": "5", "foo[a]": "[", "a,b": ",",

		"@e[c=0,r=-1]": command.TextCountZero, "@e[m=7,c=0]": command.KeyInvalidMode, "@e[m=Survival]": command.KeyInvalidMode,
		"@e[x=1,x=2]": command.KeyDuplicateArg, "@e[r=-1]": command.KeyRadiusNegative, "@e[r=1,rm=2]": command.KeyRadiusError,
		"@e[ry=181]": command.KeyRotationError, "@e[rx=-91]": command.KeyRotationError, "@e[l=4,lm=10]": command.KeyLevelError,
		"@e[name=a,name=b]": command.KeyTooManyNames, "@e[type=cow,type=pig]": command.KeyDuplicateType, "@a[type=!cow]": command.KeyInvalidPlayerType,
	} {
		sc := testScanner(line)
		_, _, err := sc.ReadSelector()
		got := ""
		switch {
		case err == nil:
		case !err.Syntax:
			got = err.Key
		case err.Start == len(line):
			got = "end"
		default:
			got = line[err.Start:err.End]
		}
		if got != want {
			t.Errorf("%s: %q, want %q", line, got, want)
		}
	}
}

// testScanner reads a line where only a few types, items and properties exist.
func testScanner(line string) *command.Scanner {
	return &command.Scanner{
		Line: line, Full: line,
		IsType:     func(s string) bool { return s == "cow" || s == "pig" },
		IsItem:     command.InFold([]string{"apple", "minecraft:apple", "stick"}),
		IsProperty: command.InFold([]string{"t:b", "t:i", "t:f", "t:e"}),
	}
}

// TestSelectorNested checks what hasitem, has_property and haspermission may say: the token
// a syntax error points at or the error's key, all as BDS 1.26.70 answers.
func TestSelectorNested(t *testing.T) {
	for args, want := range map[string]string{
		"hasitem={item=apple}": "", "hasitem={item=Apple}": "", "hasitem={item=minecraft:apple,data=-1}": "",
		"hasitem={ item = apple , quantity = 1.. }": "", "hasitem={item=apple,quantity=! 3}": "", "hasitem={item=apple,quantity=1 .. 3}": "",
		"hasitem={item=apple,quantity=..3}": "", "hasitem={item=apple,quantity=-2..3}": "", "hasitem={item=apple,item=stick}": "",
		"hasitem={item=apple,location=Slot.Inventory,slot=!0..4}": "", "hasitem=[{item=apple} ,  {item=stick}]": "",
		"hasitem={item=nosuch}": "nosuch", "hasitem={item=\"apple\"}": "\"apple\"", "hasitem={item=!apple}": "!", "hasitem={foo=1}": "foo",
		"hasitem={item=apple,quantity=1.5}": "1.5", "hasitem={item=apple,quantity=..}": "}", "hasitem={item=apple,quantity=a}": "a",
		"hasitem={item=apple,quantity=1..a}": "a", "hasitem={item=apple,quantity=1...3}": ".3", "hasitem={item=apple,quantity=\"3\"}": "\"3\"",
		"hasitem={item=apple,data=1..30}": "..", "hasitem={item=apple,data=!2}": "!", "hasitem={item=apple},": "]", "hasitem=[]": "]",
		"hasitem=!{item=apple}": "!", "hasitem=[[{item=apple}]]": "[", "hasitem={item=apple,location}": "}", "hasitem={,}": ",",
		"hasitem={item=apple,location=slot.weapon}": "slot.weapon", "hasitem=[{item=apple},]": "]",
		"hasitem={data=1}": command.KeyItemMissing, "hasitem={ITEM=apple}": command.KeyItemMissing, "c=0,hasitem={slot=1}": command.KeyItemMissing,
		"hasitem={item=apple,slot=1}": command.KeyItemNoLocation, "hasitem={item=apple,quantity=+3}": command.KeyItemQuantity,
		"hasitem={item=apple,quantity=3000000000}": command.KeyItemQuantity, "hasitem={item=apple,data=+0}": command.KeyItemData,
		"hasitem={item=apple},hasitem={item=stick}": command.KeyDuplicateArg, "hasitem={data=1},hasitem={data=1}": command.KeyItemMissing,

		"has_property={t:b=true}": "", "has_property={T:b=!false,t:i=3}": "", "has_property={t:b = ! false , t:i = 1..5 }": "",
		"has_property={t:f=1.5}": "", "has_property={t:f=..1.4}": "", "has_property={t:f=1..1.6}": "", "has_property={t:f=1.0 .. 2.0}": "",
		"has_property={t:f=1.4 ..}": "", "has_property={t:e=!\"red\"}": "", "has_property={property=!t:b}": "", "has_property={t:i=3000000000}": "",
		"has_property={nosuch=1}": "nosuch", "has_property={property=t:x}": "t:x", "has_property={t:e=red}": "red", "has_property={t:e=!red}": "red",
		"has_property={t:f=1.0..2.0}": "1.0..2.0", "has_property={t:f=1.5..}": "1.5..", "has_property={t:i=..}": "}", "has_property={t:b}": "}",
		"has_property={t:b=}": "}", "has_property={\"t:b\"=true}": "\"t:b\"", "has_property={t:i=!!3}": "!", "has_property={t:b=true,}": "}",
		"has_property={}": "}", "has_property=!{t:b=true}": "!", "has_property=[{t:b=true}]": "[", "has_property={property=t:b=1}": "=",

		"haspermission={camera=enabled,move_left=disabled}": "", "haspermission={foo=enabled}": "foo", "haspermission={camera=maybe}": "maybe",
		"haspermission={camera=!enabled}": "!", "haspermission={}": "}", "haspermission={camera=\"enabled\"}": "\"enabled\"",
		"haspermission=[{camera=enabled}]": "[", "c=0,haspermission={Camera=enabled}": command.KeyInvalidPermission, "haspermission={camera=Enabled}": command.KeyInvalidPermission,
	} {
		line := "@e[" + args + "]"
		sc := testScanner(line)
		_, _, err := sc.ReadSelector()
		got := ""
		switch {
		case err == nil:
		case !err.Syntax:
			got = err.Key
		default:
			got = line[err.Start:err.End]
		}
		if got != want {
			t.Errorf("%s: %q, want %q", line, got, want)
		}
	}
}
