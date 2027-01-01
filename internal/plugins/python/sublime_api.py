"""The low-level module some packages import directly. Only the calls that
packages are known to use are provided, on top of the inks module."""

import inks


def window_new_html_sheet(window_id, name, contents, flags=0, group=-1):
    return inks.Window(window_id).new_html_sheet(name, contents, flags, group).id()


def html_sheet_set_contents(sheet_id, html):
    inks.HtmlSheet(inks.View(sheet_id)).set_contents(html)


def view_is_valid(view_id):
    return inks.View(view_id).is_valid()
