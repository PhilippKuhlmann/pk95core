package demo

import (
	"slices"
	"strings"
)

// adRecord is a DNS record; priority, weight and port are 0 where the type has none.
type adRecord struct {
	name, kind, value           string
	ttl, priority, weight, port int
	dynamic, system             bool
}

func (rec adRecord) data(zone string) M {
	return M{"id": adMD5(rec.name + "|" + rec.kind + "|" + rec.value)[:16], "zone": zone, "name": rec.name, "type": rec.kind,
		"value": rec.value, "ttl": rec.ttl, "priority": rec.priority, "weight": rec.weight, "port": rec.port,
		"dynamic": rec.dynamic, "system": rec.system}
}

func adZones() L {
	msdcs := "_msdcs." + adRealm
	return L{
		M{"name": msdcs, "partition": "forest", "reverse": false, "record_count": len(adZoneRecords(msdcs)), "system": true},
		M{"name": adRealm, "partition": "domain", "reverse": false, "record_count": len(adZoneRecords(adRealm)), "system": false},
	}
}

// adRecords are the records of a zone filtered by type and a search text, nil for an unknown zone.
func adRecords(zone, kind, search string) any {
	if zone != adRealm && zone != "_msdcs."+adRealm {
		return nil
	}
	kind = adUpper(kind)
	search = strings.ToLower(adTrim(search))
	out := L{}
	for _, rec := range adZoneRecords(zone) {
		if (kind == "" || rec.kind == kind) && (search == "" || strings.Contains(strings.ToLower(rec.name+" "+rec.value), search)) {
			out = append(out, rec.data(zone))
		}
	}
	return out
}

// adZoneRecords are the records of a zone sorted by name, type and value.
func adZoneRecords(zone string) []adRecord {
	dc := adDCHost + "." + adRealm
	system := func(name, kind, value string) adRecord {
		return adRecord{name: name, kind: kind, value: value, ttl: 900, system: true}
	}
	srv := func(name string, port int) adRecord {
		return adRecord{name: name, kind: "SRV", value: dc, ttl: 900, weight: 100, port: port, system: true}
	}
	custom := func(name, kind, value string) adRecord {
		return adRecord{name: name, kind: kind, value: value, ttl: 3600}
	}
	soa := func(name string) adRecord {
		return adRecord{name: name, kind: "SOA", value: dc, ttl: 3600, system: true}
	}

	var rows []adRecord
	switch zone {
	case "_msdcs." + adRealm:
		msdcs := zone
		rows = []adRecord{
			soa(msdcs),
			system(msdcs, "NS", dc),
			system(adID("dsa:"+adDCHost)+"."+msdcs, "CNAME", dc),
			system("gc."+msdcs, "A", adDCIP),
			srv("_ldap._tcp.dc."+msdcs, 389),
			srv("_kerberos._tcp.dc."+msdcs, 88),
			srv("_ldap._tcp.pdc."+msdcs, 389),
			srv("_ldap._tcp.gc."+msdcs, 3268),
			srv("_ldap._tcp."+adID("domain-guid")+".domains."+msdcs, 389),
			srv("_ldap._tcp.Default-First-Site-Name._sites.dc."+msdcs, 389),
			srv("_kerberos._tcp.Default-First-Site-Name._sites.dc."+msdcs, 88),
		}
	case adRealm:
		rows = []adRecord{
			soa(adRealm),
			system(adRealm, "NS", dc),
			system(adRealm, "A", adDCIP),
			system(dc, "A", adDCIP),
			system("DomainDnsZones."+adRealm, "A", adDCIP),
			system("ForestDnsZones."+adRealm, "A", adDCIP),
			srv("_ldap._tcp."+adRealm, 389),
			srv("_kerberos._tcp."+adRealm, 88),
			srv("_kerberos._udp."+adRealm, 88),
			srv("_kpasswd._tcp."+adRealm, 464),
			srv("_kpasswd._udp."+adRealm, 464),
			srv("_gc._tcp."+adRealm, 3268),
			srv("_ldap._tcp.Default-First-Site-Name._sites."+adRealm, 389),
			srv("_kerberos._tcp.Default-First-Site-Name._sites."+adRealm, 88),
			srv("_gc._tcp.Default-First-Site-Name._sites."+adRealm, 3268),
			custom("nas01."+adRealm, "A", "192.168.10.20"),
			custom("drucker-eg."+adRealm, "A", "192.168.10.40"),
			custom("drucker-og."+adRealm, "A", "192.168.10.41"),
			custom("pk95."+adRealm, "A", "192.168.10.5"),
			custom("intranet."+adRealm, "CNAME", "wiki.muster.example"),
			custom(adRealm, "TXT", "Muster GmbH Active Directory, Ansprechpartner it@muster.example"),
		}
		for _, c := range adComputers {
			if c.name == "SRV-DC01" {
				continue
			}
			// clients register themselves (dynamic); the file server's record came with the domain join
			rec := adRecord{name: adLower(c.name) + "." + adRealm, kind: "A", value: c.ip, ttl: 1200, dynamic: true}
			if c.name == adUpper(adFileServer) {
				rec.ttl, rec.dynamic = 900, false
			}
			rows = append(rows, rec)
		}
	}
	slices.SortStableFunc(rows, func(a, b adRecord) int {
		return strings.Compare(adLower(a.name)+"\x00"+a.kind+"\x00"+a.value, adLower(b.name)+"\x00"+b.kind+"\x00"+b.value)
	})
	return rows
}
